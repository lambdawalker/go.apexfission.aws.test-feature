package stack

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type mockCloud struct {
	mu        sync.Mutex
	resources map[string]pulumi.MockResourceArgs
	zone      string
	duplicate bool
}

func (m *mockCloud) Call(a pulumi.MockCallArgs) (resource.PropertyMap, error) {
	switch a.Token {
	case "aws:route53/getZones:getZones":
		return resource.NewPropertyMapFromMap(map[string]any{"ids": []string{"Z123"}}), nil
	case "aws:route53/getZone:getZone":
		return resource.NewPropertyMapFromMap(map[string]any{"name": m.zone + ".", "zoneId": "Z123", "privateZone": false}), nil
	case "cloudflare:index/getZones:getZones":
		zones := []any{}
		if a.Args["name"].StringValue() != m.zone {
			return resource.NewPropertyMapFromMap(map[string]any{"results": zones}), nil
		}
		zones = append(zones, map[string]any{"name": m.zone, "id": "0123456789abcdef0123456789abcdef"})
		if m.duplicate {
			zones = append(zones, map[string]any{"name": m.zone, "id": "abcdef0123456789abcdef0123456789"})
		}
		return resource.NewPropertyMapFromMap(map[string]any{"results": zones}), nil
	}
	return nil, fmt.Errorf("unexpected lookup %s", a.Token)
}
func (m *mockCloud) NewResource(a pulumi.MockResourceArgs) (string, resource.PropertyMap, error) {
	m.mu.Lock()
	m.resources[a.Name] = a
	m.mu.Unlock()
	state := a.Inputs.Copy()
	if _, ok := state["name"]; !ok {
		state["name"] = resource.NewStringProperty(a.Name)
	}
	state["arn"] = resource.NewStringProperty("arn:aws:fixture:us-east-2:123456789012:" + a.Name)
	switch a.TypeToken {
	case "aws:lambda/function:Function":
		state["invokeArn"] = resource.NewStringProperty("arn:aws:apigateway:fixture:lambda")
	case "aws:apigatewayv2/api:Api":
		state["apiEndpoint"] = resource.NewStringProperty("https://fixture.execute-api.us-east-2.amazonaws.com")
		state["executionArn"] = resource.NewStringProperty("arn:aws:execute-api:us-east-2:123456789012:fixture")
	case "aws:acm/certificate:Certificate":
		host := a.Inputs["domainName"].StringValue()
		state["domainValidationOptions"] = resource.NewPropertyValue([]any{map[string]any{"domainName": host, "resourceRecordName": "_proof." + host, "resourceRecordType": "CNAME", "resourceRecordValue": "_token.acm-validations.aws."}})
	case "aws:apigatewayv2/domainName:DomainName":
		state["domainNameConfiguration"] = resource.NewPropertyValue(map[string]any{"targetDomainName": "fixture.execute-api.us-east-2.amazonaws.com"})
	}
	return a.Name + "-id", state, nil
}
func runFixture(t *testing.T, index bool, provider string, m pulumi.MockResourceMonitor, overrides ...map[string]string) error {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bootstrap"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := map[string]string{"fixture:archive": dir, "fixture:deploymentRegion": "us-east-2"}
	if provider != "" {
		cfg["fixture:deploymentDNSProvider"] = provider
		cfg["fixture:deploymentDomain"] = "example.com"
		cfg["fixture:deploymentHostname"] = "dev-lion-123.example.com"
	}
	for _, values := range overrides {
		for key, value := range values {
			cfg["fixture:"+key] = value
		}
	}
	return pulumi.RunErr(func(ctx *pulumi.Context) error { return Run(ctx, index) }, pulumi.WithMocks("fixture", "dev", m), func(info *pulumi.RunInfo) { info.Config = cfg })
}
func TestDomainsPreserveExistingResourcesAndUseOnlyChosenProvider(t *testing.T) {
	for _, index := range []bool{false, true} {
		for _, provider := range []string{"", "route53", "cloudflare"} {
			t.Run(fmt.Sprintf("index=%t/%s", index, provider), func(t *testing.T) {
				m := &mockCloud{resources: map[string]pulumi.MockResourceArgs{}, zone: "example.com"}
				if err := runFixture(t, index, provider, m); err != nil {
					t.Fatal(err)
				}
				checkResourceDescriptions(t, m.resources, index)
				base := map[string]string{"role": "aws:iam/role:Role", "logs": "aws:cloudwatch/logGroup:LogGroup", "policy": "aws:iam/rolePolicy:RolePolicy", "handler": "aws:lambda/function:Function", "api": "aws:apigatewayv2/api:Api", "stage": "aws:apigatewayv2/stage:Stage", "integration": "aws:apigatewayv2/integration:Integration"}
				routes := []string{"greeting", "health"}
				if index {
					routes = []string{"list", "change"}
					base["directory"] = "aws:dynamodb/table:Table"
				}
				for _, r := range routes {
					base[r+"Route"] = "aws:apigatewayv2/route:Route"
					base[r+"Permission"] = "aws:lambda/permission:Permission"
				}
				for name, typ := range base {
					if m.resources[name].TypeToken != typ {
						t.Errorf("changed existing identity %s", name)
					}
				}
				if index && !m.resources["directory"].RegisterRPC.GetProtect() {
					t.Fatal("directory lost deletion protection")
				}
				if m.resources["stage"].Inputs["name"].StringValue() != "$default" {
					t.Fatal("stage changed")
				}
				integration := m.resources["integration"].Inputs
				if integration["integrationMethod"].StringValue() != "POST" || integration["integrationUri"].StringValue() != "arn:aws:fixture:us-east-2:123456789012:handler" {
					t.Fatal("HTTP API must invoke the Lambda ARN using POST independently of the public route method")
				}
				access := m.resources["stage"].Inputs["accessLogSettings"].ObjectValue()
				if !strings.Contains(access["destinationArn"].StringValue(), "apiLogs") || !strings.Contains(access["format"].StringValue(), "$context.integrationErrorMessage") || !strings.Contains(access["format"].StringValue(), "$context.requestId") {
					t.Fatal("API Gateway integration failures must have correlated access logs")
				}
				if m.resources["apiLogs"].Inputs["retentionInDays"].NumberValue() != 7 {
					t.Fatal("API logs must have bounded retention")
				}
				if index && m.resources["changeRoute"].Inputs["authorizationType"].StringValue() != "AWS_IAM" {
					t.Fatal("publication route lost IAM auth")
				}
				if provider == "" {
					if _, ok := m.resources["domain"]; ok {
						t.Fatal("legacy stack gained domain")
					}
					return
				}
				if m.resources["domain"].Inputs["domainName"].StringValue() != "dev-lion-123.example.com" {
					t.Fatal("wrong stack domain")
				}
				for _, name := range []string{"domainDNS", "certificateDNS"} {
					r := m.resources[name]
					if provider == "route53" && r.TypeToken != "aws:route53/record:Record" {
						t.Fatal("wrong DNS provider")
					}
					if provider == "cloudflare" && (r.TypeToken != "cloudflare:index/dnsRecord:DnsRecord" || r.Inputs["proxied"].BoolValue()) {
						t.Fatal("Cloudflare records must be DNS only")
					}
				}
				cert := m.resources["certificateDNS"]
				if cert.Inputs["name"].StringValue() != "_proof.dev-lion-123.example.com" {
					t.Fatal("missing ACM validation record")
				}
				for _, r := range m.resources {
					if strings.HasPrefix(r.TypeToken, "cloudflare:") && provider != "cloudflare" {
						t.Fatal("unexpected Cloudflare resource")
					}
				}
			})
		}
	}
}

// Check the contract between the report catalog and native resource metadata,
// including all resources in both DNS variants and the legacy AWS endpoint.
func checkResourceDescriptions(t *testing.T, resources map[string]pulumi.MockResourceArgs, index bool) {
	t.Helper()
	raw, err := os.ReadFile("../../../deploy.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		DiscoveryStack struct{ ArtifactDescriptions map[string]string }
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	catalog := manifest.DiscoveryStack.ArtifactDescriptions
	// IAM and CloudWatch Logs restrict tag punctuation in addition to length.
	// https://docs.aws.amazon.com/AmazonCloudWatchLogs/latest/APIReference/API_TagResource.html
	tagValue := regexp.MustCompile(`^[\p{L}\p{Z}\p{N}_.:/=+\-@]*$`)
	for name, a := range resources {
		if strings.HasPrefix(a.TypeToken, "pulumi:") {
			continue
		}
		if index && strings.TrimSpace(catalog[name]) == "" {
			t.Errorf("index resource %s has no purpose in deploy.json", name)
		}
		var fields []resource.PropertyValue
		if v, ok := a.Inputs["description"]; ok {
			fields = append(fields, v)
		}
		if v, ok := a.Inputs["comment"]; ok {
			fields = append(fields, v)
		}
		if tags := a.Inputs["tags"]; tags.IsObject() {
			for key, value := range tags.ObjectValue() {
				if !value.IsString() || len(value.StringValue()) > 256 || !tagValue.MatchString(value.StringValue()) {
					t.Errorf("invalid cloud tag %s on %s", key, name)
				}
			}
			if v, ok := tags.ObjectValue()["Description"]; ok {
				fields = append(fields, v)
			}
		}
		if index {
			if _, native := indexPurposes[name]; native && len(fields) == 0 && !strings.HasPrefix(a.TypeToken, "aws:route53/") {
				t.Errorf("index resource %s supports cloud metadata but has none", name)
			}
			for _, v := range fields {
				if !v.IsString() || v.StringValue() != catalog[name] || len(v.StringValue()) > 256 {
					t.Errorf("native purpose for %s differs from report catalog or exceeds tag limit", name)
				}
			}
		} else if len(fields) != 0 {
			t.Errorf("index metadata leaked into environment resource %s", name)
		}
	}
}
func TestWrongOrAmbiguousZoneIsRejected(t *testing.T) {
	for _, provider := range []string{"route53", "cloudflare"} {
		m := &mockCloud{resources: map[string]pulumi.MockResourceArgs{}, zone: "other.com"}
		if err := runFixture(t, false, provider, m); err == nil {
			t.Fatal("wrong zone accepted", provider)
		}
	}
	m := &mockCloud{resources: map[string]pulumi.MockResourceArgs{}, zone: "example.com", duplicate: true}
	if err := runFixture(t, false, "cloudflare", m); err == nil {
		t.Fatal("ambiguous Cloudflare zone accepted")
	}
}
