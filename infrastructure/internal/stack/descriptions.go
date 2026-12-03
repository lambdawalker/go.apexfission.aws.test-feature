package stack

import "github.com/pulumi/pulumi/sdk/v3/go/pulumi"

// Keep cloud-console purposes aligned with DiscoveryStack.ArtifactDescriptions
// in deploy.json. The infrastructure tests check both surfaces and full catalog coverage.
var indexPurposes = map[string]string{
	"directory":         "Stores published environment IDs and revisions with their public API URLs for this deployment. Revision checks prevent stale updates. Clients read through the index API. Retirement removes a published entry.",
	"handler":           "Serves GET /v1/environments from DynamoDB and processes IAM-authorized publication and retirement with revision checks. Clients and agents use it to find environment API URLs. The wizard updates it during deployment and teardown.",
	"role":              "Execution identity assumed by the shared index Lambda. Its inline policy grants access to the directory table and Lambda logs.",
	"logs":              "Keeps shared index Lambda runtime and application logs for 7 days. Inspect these when a directory request reaches the handler but fails.",
	"api":               "Exposes the shared environment directory over HTTPS. GET lists public environment metadata. IAM-authorized POST requests reserve revisions and publish URLs or retire entries.",
	"apiLogs":           "Keeps shared index API Gateway request IDs with routes and HTTP statuses plus integration errors for 7 days. Use request IDs to investigate failed Lambda invocations. Request and response bodies are excluded.",
	"stage":             "Publishes shared index routes on the default API stage with a 5 requests/second rate limit and burst limit of 10. Sends request status and integration errors to the API access log group.",
	"integration":       "Forwards shared index HTTP requests to the directory Lambda using AWS proxy payload format 2.0. Carries API Gateway IAM authorization context to the handler for write checks.",
	"domainCertificate": "Provides the ACM TLS certificate for the shared index HTTPS hostname. DNS validation proves control of that hostname. API Gateway uses the certificate to serve the directory securely.",
	"domain":            "Binds the shared index hostname to a regional API Gateway endpoint with its ACM certificate and TLS 1.2 policy. Clients use this hostname to discover environment URLs.",
	"certificateDNS":    "Publishes the ACM DNS validation CNAME for the shared index hostname in the selected public zone. Retain it while the certificate is used so ACM can renew it.",
	"domainDNS":         "Resolves the shared index hostname to the regional API Gateway target. Uses a CNAME in the selected public zone. Cloudflare proxying is disabled.",
}

func indexDescription(index bool, name string) pulumi.StringPtrInput {
	if !index {
		return nil
	}
	return pulumi.String(indexPurposes[name])
}

func indexTags(index bool, name string) pulumi.StringMap {
	if !index {
		return nil
	}
	return pulumi.StringMap{
		"Component":   pulumi.String("shared-index"),
		"Description": pulumi.String(indexPurposes[name]),
	}
}
