package stack

import (
	"encoding/json"
	"fmt"
	"github.com/lambdawalker/go.infra.composer/reporting"
	"github.com/lambdawalker/go.infra.composer/reporting/pulumicli"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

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
func runFixture(t *testing.T, provider string, m pulumi.MockResourceMonitor, overrides ...map[string]string) error {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bootstrap"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := map[string]string{"fixture:archive": dir}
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
	return pulumi.RunErr(Run, pulumi.WithMocks("fixture", "dev", m), func(info *pulumi.RunInfo) { info.Config = cfg })
}
func TestDomainsPreserveExistingResourcesAndUseOnlyChosenProvider(t *testing.T) {

	for _, provider := range []string{"", "route53", "cloudflare"} {
		t.Run(provider, func(t *testing.T) {
			m := &mockCloud{resources: map[string]pulumi.MockResourceArgs{}, zone: "example.com"}
			if err := runFixture(t, provider, m); err != nil {
				t.Fatal(err)
			}
			checkGroups(t, m.resources)
			checkResourceDescriptions(t, m.resources)
			base := map[string]string{"role": "aws:iam/role:Role", "logs": "aws:cloudwatch/logGroup:LogGroup", "policy": "aws:iam/rolePolicy:RolePolicy", "handler": "aws:lambda/function:Function", "api": "aws:apigatewayv2/api:Api", "stage": "aws:apigatewayv2/stage:Stage", "integration": "aws:apigatewayv2/integration:Integration"}
			routes := []string{"greeting", "health"}
			for _, r := range routes {
				base[r+"Route"] = "aws:apigatewayv2/route:Route"
				base[r+"Permission"] = "aws:lambda/permission:Permission"
			}
			for name, typ := range base {
				if m.resources[name].TypeToken != typ {
					t.Errorf("changed existing identity %s", name)
				}
			}
			if m.resources["stage"].Inputs["name"].StringValue() != "$default" {
				t.Fatal("stage changed")
			}
			{
				integration := m.resources["integration"].Inputs
				if integration["integrationMethod"].StringValue() != "POST" || integration["integrationUri"].StringValue() != "arn:aws:fixture:us-east-2:123456789012:handler" {
					t.Fatal("invalid test app integration")
				}
			}

			access := m.resources["stage"].Inputs["accessLogSettings"].ObjectValue()
			if !strings.Contains(access["destinationArn"].StringValue(), "apiLogs") || !strings.Contains(access["format"].StringValue(), "$context.integrationErrorMessage") || !strings.Contains(access["format"].StringValue(), "$context.requestId") {
				t.Fatal("API Gateway integration failures must have correlated access logs")
			}
			if m.resources["apiLogs"].Inputs["retentionInDays"].NumberValue() != 7 {
				t.Fatal("API logs must have bounded retention")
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

// Check the contract between the report catalog and native resource metadata,
// including all resources in both DNS variants and the legacy AWS endpoint.
const (
	fixtureURN = "urn:pulumi:dev::fixture::"
	featureURN = fixtureURN + "apexfission:greeting:Feature::greeting"
	appURN     = fixtureURN + "apexfission:greeting:TestApp::test-app"
)

func expectedParent(name string) string {
	switch name {
	case "greeting", "test-app":
		return ""
	case "handler", "logs", "role", "policy", "greetingPermission", "healthPermission":
		return featureURN
	default:
		return appURN
	}
}

func checkGroups(t *testing.T, resources map[string]pulumi.MockResourceArgs) {
	t.Helper()
	for name, urn := range map[string]string{"greeting": featureURN, "test-app": appURN} {
		r := resources[name]
		if fixtureURN+r.TypeToken+"::"+name != urn || r.RegisterRPC.GetCustom() {
			t.Fatalf("missing logical component %s", name)
		}
	}
	for name, r := range resources {
		parent := r.RegisterRPC.GetParent()
		if want := expectedParent(name); want == "" {
			if parent != "" && !strings.Contains(parent, "::pulumi:pulumi:Stack::") {
				t.Errorf("nested group %s under %s", name, parent)
			}
			continue
		} else if parent != want {
			t.Errorf("%s parent %s, want %s", name, parent, want)
		}
		found := false
		for _, a := range r.RegisterRPC.GetAliases() {
			if a.GetSpec().GetNoParent() && a.GetSpec().GetName() == "" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s missing old stack-root alias", name)
		}
	}
}

func checkResourceDescriptions(t *testing.T, resources map[string]pulumi.MockResourceArgs) {
	t.Helper()
	raw, err := os.ReadFile("../../../deploy.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		ArtifactAttachments map[string]string
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	// Feed the report reader the same resource identities, inputs and dependency
	// fields it receives in a Pulumi stack export.
	var rows []map[string]any
	for name, a := range resources {
		typ := a.TypeToken
		parent := a.RegisterRPC.GetParent()
		if parent == featureURN || parent == appURN {
			typ = strings.Split(parent, "::")[2] + "$" + typ
		}
		urn := fixtureURN + typ + "::" + name
		props := map[string][]string{}
		for key, deps := range a.RegisterRPC.GetPropertyDependencies() {
			props[key] = deps.GetUrns()
		}
		inputs := map[string]any{}
		for _, key := range []resource.PropertyKey{"function", "role", "apiId", "domainName", "loggingConfig", "accessLogSettings"} {
			if val, ok := a.Inputs[key]; ok {
				inputs[string(key)] = val.Mappable()
			}
		}
		rows = append(rows, map[string]any{"urn": urn, "parent": parent, "custom": a.RegisterRPC.GetCustom(), "type": a.TypeToken, "id": name + "-id", "inputs": inputs,
			"outputs":      map[string]string{"name": name, "arn": "arn:aws:fixture:us-east-2:123456789012:" + name},
			"dependencies": a.RegisterRPC.GetDependencies(), "propertyDependencies": props})
	}
	export, err := json.Marshal(map[string]any{"deployment": map[string]any{"resources": rows}})
	if err != nil {
		t.Fatal(err)
	}
	items, err := pulumicli.ReadState(strings.NewReader(string(export)), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != len(resources) {
		t.Fatalf("report retained %d of %d resources", len(items), len(resources))
	}
	links := reporting.ResolveAttachments(items, manifest.ArtifactAttachments)
	hosts := map[string]string{}
	for _, a := range items {
		want := expectedParent(a.Name)
		if a.Parent != want || a.Component != (want == "") {
			t.Errorf("unexpected report hierarchy for %s: parent %s, component %t", a.Name, a.Parent, a.Component)
		}
		if key := links[a.Key]; key != "" {
			parts := strings.Split(key, "::")
			hosts[a.Name] = parts[len(parts)-1]
		}
	}

	// IAM and CloudWatch Logs restrict tag punctuation in addition to length.
	// https://docs.aws.amazon.com/AmazonCloudWatchLogs/latest/APIReference/API_TagResource.html
	tagValue := regexp.MustCompile(`^[\p{L}\p{Z}\p{N}_.:/=+\-@]*$`)
	for name, a := range resources {
		if strings.HasPrefix(a.TypeToken, "pulumi:") {
			continue
		}
		checkReportHost(t, a, hosts[name], resources)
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
		if name == "api" || name == "handler" || name == "role" {
			if v := a.Inputs["description"]; !v.IsString() || v.StringValue() == "" || strings.Contains(v.StringValue(), "shared") {
				t.Errorf("missing environment purpose on %s", name)
			}
			continue
		}
		if len(fields) != 0 {
			t.Errorf("index metadata leaked into environment resource %s", name)
		}
	}
}
func TestWrongOrAmbiguousZoneIsRejected(t *testing.T) {
	for _, provider := range []string{"route53", "cloudflare"} {
		m := &mockCloud{resources: map[string]pulumi.MockResourceArgs{}, zone: "other.com"}
		if err := runFixture(t, provider, m); err == nil {
			t.Fatal("wrong zone accepted", provider)
		}
	}
	m := &mockCloud{resources: map[string]pulumi.MockResourceArgs{}, zone: "example.com", duplicate: true}
	if err := runFixture(t, "cloudflare", m); err == nil {
		t.Fatal("ambiguous Cloudflare zone accepted")
	}
}

func checkReportHost(t *testing.T, a pulumi.MockResourceArgs, host string, resources map[string]pulumi.MockResourceArgs) {
	t.Helper()
	parent := resources[host]
	arn := func(name string) string { return "arn:aws:fixture:us-east-2:123456789012:" + name }
	input := func(key resource.PropertyKey) string {
		v := a.Inputs[key]
		if v.IsString() {
			return v.StringValue()
		}
		return ""
	}
	valid := false
	switch a.TypeToken {
	case "apexfission:greeting:Feature", "apexfission:greeting:TestApp", "aws:lambda/function:Function", "aws:apigatewayv2/api:Api", "aws:dynamodb/table:Table", "aws:acm/certificate:Certificate", "aws:apigatewayv2/domainName:DomainName":
		valid = host == ""
	case "aws:apigatewayv2/route:Route", "aws:apigatewayv2/stage:Stage", "aws:apigatewayv2/integration:Integration":
		valid = parent.TypeToken == "aws:apigatewayv2/api:Api" && input("apiId") == host+"-id"
	case "aws:lambda/permission:Permission":
		valid = parent.TypeToken == "aws:lambda/function:Function" && input("function") == host
	case "aws:iam/rolePolicy:RolePolicy":
		valid = parent.TypeToken == "aws:iam/role:Role" && input("role") == host
	case "aws:iam/role:Role":
		valid = parent.TypeToken == "aws:lambda/function:Function" && parent.Inputs["role"].StringValue() == arn(a.Name)
	case "aws:cloudwatch/logGroup:LogGroup":
		switch parent.TypeToken {
		case "aws:lambda/function:Function":
			valid = parent.Inputs["loggingConfig"].ObjectValue()["logGroup"].StringValue() == a.Name
		case "aws:apigatewayv2/stage:Stage":
			valid = parent.Inputs["accessLogSettings"].ObjectValue()["destinationArn"].StringValue() == arn(a.Name)
		}
	case "aws:apigatewayv2/apiMapping:ApiMapping":
		valid = parent.TypeToken == "aws:apigatewayv2/domainName:DomainName" && input("domainName") == parent.Inputs["domainName"].StringValue()
	case "aws:acm/certificateValidation:CertificateValidation":
		valid = parent.TypeToken == "aws:acm/certificate:Certificate" && input("certificateArn") == arn(host)
	case "aws:route53/record:Record", "cloudflare:index/dnsRecord:DnsRecord":
		valid = (a.Name == "certificateDNS" && parent.TypeToken == "aws:acm/certificate:Certificate") ||
			(a.Name == "domainDNS" && parent.TypeToken == "aws:apigatewayv2/domainName:DomainName")
	}
	if !valid {
		t.Errorf("report attachment %s (%s) -> %q disagrees with stack resources", a.Name, a.TypeToken, host)
	}
}
