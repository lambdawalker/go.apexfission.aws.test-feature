// Package stack provisions the shared index and greeting app with the same DNS policy.
package stack

import (
	"fmt"

	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/apigatewayv2"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/cloudwatch"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/dynamodb"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/iam"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/lambda"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

// Run retains the logical names of the original YAML stacks so upgrades keep
// their existing tables, Lambdas, IAM roles, HTTP APIs, routes, and log groups.
func Run(ctx *pulumi.Context, index bool) error {
	c := config.New(ctx, "")
	domain, err := readDomain(c)
	if err != nil {
		return err
	}
	var table *dynamodb.Table
	if index {
		table, err = dynamodb.NewTable(ctx, "directory", &dynamodb.TableArgs{
			Tags:        indexTags(index, "directory"),
			BillingMode: pulumi.String("PAY_PER_REQUEST"), HashKey: pulumi.String("id"),
			Attributes: dynamodb.TableAttributeArray{&dynamodb.TableAttributeArgs{Name: pulumi.String("id"), Type: pulumi.String("S")}},
		}, pulumi.Protect(true))
		if err != nil {
			return err
		}
	}
	role, err := iam.NewRole(ctx, "role", &iam.RoleArgs{Description: indexDescription(index, "role"), Tags: indexTags(index, "role"), AssumeRolePolicy: pulumi.String(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"lambda.amazonaws.com"},"Action":"sts:AssumeRole"}]}`)})
	if err != nil {
		return err
	}
	logs, err := cloudwatch.NewLogGroup(ctx, "logs", &cloudwatch.LogGroupArgs{Tags: indexTags(index, "logs"), RetentionInDays: pulumi.Int(7)})
	if err != nil {
		return err
	}
	statements := pulumi.Array{pulumi.Map{"Effect": pulumi.String("Allow"), "Action": pulumi.ToStringArray([]string{"logs:CreateLogStream", "logs:PutLogEvents"}), "Resource": pulumi.Sprintf("%s:*", logs.Arn)}}
	if index {
		statements = append(statements, pulumi.Map{"Effect": pulumi.String("Allow"), "Action": pulumi.ToStringArray([]string{"dynamodb:Scan", "dynamodb:UpdateItem"}), "Resource": table.Arn})
	}
	policyJSON := pulumi.JSONMarshal(pulumi.Map{"Version": pulumi.String("2012-10-17"), "Statement": statements})
	policy, err := iam.NewRolePolicy(ctx, "policy", &iam.RolePolicyArgs{Role: role.Name, Policy: policyJSON})
	if err != nil {
		return err
	}
	handlerArgs := &lambda.FunctionArgs{Code: pulumi.NewFileArchive(c.Require("archive")), Role: role.Arn, Handler: pulumi.String("bootstrap"), Runtime: pulumi.String("provided.al2023"), Architectures: pulumi.StringArray{pulumi.String("arm64")}, MemorySize: pulumi.Int(128), Timeout: pulumi.Int(10), LoggingConfig: &lambda.FunctionLoggingConfigArgs{LogFormat: pulumi.String("Text"), LogGroup: logs.Name}}
	if index {
		handlerArgs.Description = indexDescription(index, "handler")
		handlerArgs.Tags = indexTags(index, "handler")
		handlerArgs.Environment = &lambda.FunctionEnvironmentArgs{Variables: pulumi.StringMap{"DISCOVERY_TABLE": table.Name}}
	}
	handler, err := lambda.NewFunction(ctx, "handler", handlerArgs, pulumi.DependsOn([]pulumi.Resource{policy}))
	if err != nil {
		return err
	}
	api, err := apigatewayv2.NewApi(ctx, "api", &apigatewayv2.ApiArgs{Description: indexDescription(index, "api"), Tags: indexTags(index, "api"), ProtocolType: pulumi.String("HTTP")})
	if err != nil {
		return err
	}
	apiLogs, err := cloudwatch.NewLogGroup(ctx, "apiLogs", &cloudwatch.LogGroupArgs{Tags: indexTags(index, "apiLogs"), RetentionInDays: pulumi.Int(7)})
	if err != nil {
		return err
	}
	stage, err := apigatewayv2.NewStage(ctx, "stage", &apigatewayv2.StageArgs{
		Description: indexDescription(index, "stage"), Tags: indexTags(index, "stage"),
		ApiId: api.ID(), Name: pulumi.String("$default"), AutoDeploy: pulumi.Bool(true),
		DefaultRouteSettings: &apigatewayv2.StageDefaultRouteSettingsArgs{ThrottlingRateLimit: pulumi.Float64(5), ThrottlingBurstLimit: pulumi.Int(10)},
		AccessLogSettings: &apigatewayv2.StageAccessLogSettingsArgs{
			DestinationArn: apiLogs.Arn,
			Format:         pulumi.String(`{"requestId":"$context.requestId","routeKey":"$context.routeKey","status":"$context.status","integrationError":"$context.integrationErrorMessage"}`),
		},
	})
	if err != nil {
		return err
	}
	integration, err := apigatewayv2.NewIntegration(ctx, "integration", &apigatewayv2.IntegrationArgs{
		Description: indexDescription(index, "integration"),
		ApiId:       api.ID(), IntegrationType: pulumi.String("AWS_PROXY"), IntegrationUri: handler.Arn,
		IntegrationMethod: pulumi.String("POST"), PayloadFormatVersion: pulumi.String("2.0"),
	})
	if err != nil {
		return err
	}
	routes := []struct{ name, method, path, permission, auth string }{{"greeting", "GET", "/greeting", "/greeting", "NONE"}, {"health", "GET", "/health", "/health", "NONE"}}
	if index {
		routes = []struct{ name, method, path, permission, auth string }{{"list", "GET", "/v1/environments", "/v1/environments", "NONE"}, {"change", "POST", "/v1/environments/{environment}/changes", "/v1/environments/*/changes", "AWS_IAM"}}
	}
	for _, r := range routes {
		_, err = apigatewayv2.NewRoute(ctx, r.name+"Route", &apigatewayv2.RouteArgs{ApiId: api.ID(), RouteKey: pulumi.String(r.method + " " + r.path), AuthorizationType: pulumi.String(r.auth), Target: pulumi.Sprintf("integrations/%s", integration.ID())})
		if err != nil {
			return err
		}
		_, err = lambda.NewPermission(ctx, r.name+"Permission", &lambda.PermissionArgs{Action: pulumi.String("lambda:InvokeFunction"), Function: handler.Name, Principal: pulumi.String("apigateway.amazonaws.com"), SourceArn: pulumi.Sprintf("%s/$default/%s%s", api.ExecutionArn, r.method, r.permission)})
		if err != nil {
			return err
		}
	}
	endpoint := api.ApiEndpoint
	if domain.Provider != "" {
		endpoint, err = customDomain(ctx, domain, api, stage, index)
		if err != nil {
			return fmt.Errorf("configure domain: %w", err)
		}
	}
	ctx.Export("apiLogGroup", apiLogs.Name)
	ctx.Export("lambdaLogGroup", logs.Name)
	if index {
		ctx.Export("discoveryURL", pulumi.Sprintf("%s/v1/environments", endpoint))
		ctx.Export("discoveryRegion", pulumi.String(c.Require("deploymentRegion")))
		ctx.Export("discoveryExecutionArn", api.ExecutionArn)
	} else {
		ctx.Export("testAppURL", endpoint)
	}
	return nil
}
