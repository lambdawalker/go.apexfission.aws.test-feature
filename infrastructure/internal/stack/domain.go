package stack

import (
	"fmt"
	"strings"

	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/acm"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/apigatewayv2"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/route53"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

// Register the small DNS surface directly, with a pinned provider schema.
const cloudflareVersion = "6.24.0"

type domainSettings struct{ Provider, Base, ZoneID, Hostname string }

func readDomain(c *config.Config) (domainSettings, error) {
	d := domainSettings{c.Get("deploymentDNSProvider"), c.Get("deploymentDomain"), c.Get("deploymentDNSZoneID"), c.Get("deploymentHostname")}
	// Existing stacks remain readable/removable before their first domain upgrade.
	if d == (domainSettings{}) {
		return d, nil
	}
	if (d.Provider != "route53" && d.Provider != "cloudflare") || d.Base == "" || !strings.HasSuffix(d.Hostname, "."+d.Base) || strings.ContainsAny(d.Hostname, " /:*\n") {
		return d, fmt.Errorf("invalid deployment domain configuration; use the deployment wizard")
	}
	return d, nil
}

func customDomain(ctx *pulumi.Context, d domainSettings, api *apigatewayv2.Api, stage *apigatewayv2.Stage) (pulumi.StringOutput, error) {
	empty := pulumi.String("").ToStringOutput()
	// Look up the selected zone, including explicit IDs, to avoid editing another zone.
	if d.Provider == "route53" {
		args := &route53.LookupZoneArgs{PrivateZone: pulumi.BoolRef(false)}
		if d.ZoneID != "" {
			args.ZoneId = &d.ZoneID
		} else {
			args.Name = &d.Base
		}
		zone, err := route53.LookupZone(ctx, args)
		if err != nil {
			return empty, err
		}
		if strings.TrimSuffix(zone.Name, ".") != d.Base || (zone.PrivateZone != nil && *zone.PrivateZone) {
			return empty, fmt.Errorf("Route 53 zone does not match public domain %s", d.Base)
		}
		d.ZoneID = zone.ZoneId
	} else {
		var zones struct {
			Results []struct {
				Id   string `pulumi:"id"`
				Name string `pulumi:"name"`
			} `pulumi:"results"`
		}
		err := ctx.Invoke("cloudflare:index/getZones:getZones", map[string]any{"name": d.Base}, &zones, pulumi.Version(cloudflareVersion))
		if err != nil {
			return empty, err
		}
		matches := []string{}
		for _, zone := range zones.Results {
			if zone.Name == d.Base && (d.ZoneID == "" || zone.Id == d.ZoneID) {
				matches = append(matches, zone.Id)
			}
		}
		if len(matches) != 1 {
			return empty, fmt.Errorf("expected one Cloudflare zone for %s; check token access or supply its zone ID", d.Base)
		}
		d.ZoneID = matches[0]
	}
	cert, err := acm.NewCertificate(ctx, "domainCertificate", &acm.CertificateArgs{DomainName: pulumi.String(d.Hostname), ValidationMethod: pulumi.String("DNS")})
	if err != nil {
		return empty, err
	}
	validation := cert.DomainValidationOptions.Index(pulumi.Int(0))
	validationRecord, err := dnsRecord(ctx, d, "certificateDNS", validation.ResourceRecordName().Elem(), validation.ResourceRecordType().Elem(), validation.ResourceRecordValue().Elem())
	if err != nil {
		return empty, err
	}
	validated, err := acm.NewCertificateValidation(ctx, "domainCertificateValidation", &acm.CertificateValidationArgs{CertificateArn: cert.Arn, ValidationRecordFqdns: pulumi.StringArray{validation.ResourceRecordName().Elem()}}, pulumi.DependsOn([]pulumi.Resource{validationRecord}))
	if err != nil {
		return empty, err
	}
	domain, err := apigatewayv2.NewDomainName(ctx, "domain", &apigatewayv2.DomainNameArgs{DomainName: pulumi.String(d.Hostname), DomainNameConfiguration: &apigatewayv2.DomainNameDomainNameConfigurationArgs{CertificateArn: validated.CertificateArn, EndpointType: pulumi.String("REGIONAL"), SecurityPolicy: pulumi.String("TLS_1_2")}})
	if err != nil {
		return empty, err
	}
	_, err = apigatewayv2.NewApiMapping(ctx, "domainMapping", &apigatewayv2.ApiMappingArgs{ApiId: api.ID(), DomainName: domain.DomainName, Stage: stage.Name})
	if err != nil {
		return empty, err
	}
	_, err = dnsRecord(ctx, d, "domainDNS", pulumi.String(d.Hostname), pulumi.String("CNAME"), domain.DomainNameConfiguration.TargetDomainName().Elem())
	if err != nil {
		return empty, err
	}
	return pulumi.String("https://" + d.Hostname).ToStringOutput(), nil
}

func dnsRecord(ctx *pulumi.Context, d domainSettings, name string, recordName, recordType, value pulumi.StringInput) (pulumi.Resource, error) {
	if d.Provider == "cloudflare" {
		record := &pulumi.CustomResourceState{}
		err := ctx.RegisterResource("cloudflare:index/dnsRecord:DnsRecord", name, pulumi.Map{
			"zoneId": pulumi.String(d.ZoneID), "name": recordName, "type": recordType, "content": value, "ttl": pulumi.Int(60), "proxied": pulumi.Bool(false),
		}, record, pulumi.Version(cloudflareVersion))
		return record, err
	}
	return route53.NewRecord(ctx, name, &route53.RecordArgs{ZoneId: pulumi.String(d.ZoneID), Name: recordName, Type: recordType, Records: pulumi.StringArray{value}, Ttl: pulumi.Int(60)})
}
