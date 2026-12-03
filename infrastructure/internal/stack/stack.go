// Package stack provisions the shared index and greeting app with the same DNS policy.
package stack

import (
	"fmt"

	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/apigatewayv2"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/cloudwatch"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/iam"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/lambda"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

// Run preserves the shared API, directory table and domain resource identities.
func Run(ctx *pulumi.Context, index bool) error {
	c := config.New(ctx, "")
	domain, err := readDomain(c)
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
		AccessLogSettings:    &apigatewayv2.StageAccessLogSettingsArgs{DestinationArn: apiLogs.Arn, Format: pulumi.String(`{"requestId":"$context.requestId","routeKey":"$context.routeKey","status":"$context.status","integrationError":"$context.integrationErrorMessage"}`)},
	})
	if err != nil {
		return err
	}
	if index {
		err = deployIndexFunctions(ctx, c, api)
	} else {
		err = deployTestApp(ctx, c, api)
	}
	if err != nil {
		return err
	}
	endpoint := api.ApiEndpoint
	if domain.Provider != "" {
		endpoint, err = customDomain(ctx, domain, api, stage, index)
		if err != nil {
			return fmt.Errorf("configure domain: %w", err)
		}
	}
	ctx.Export("apiLogGroup", apiLogs.Name)
	if index {
		ctx.Export("discoveryURL", pulumi.Sprintf("%s/v1/environments", endpoint))
		ctx.Export("discoveryRegion", pulumi.String(c.Require("deploymentRegion")))
		ctx.Export("discoveryExecutionArn", api.ExecutionArn)
	} else {
		ctx.Export("testAppURL", endpoint)
	}
	return nil
}

const lambdaTrust = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"lambda.amazonaws.com"},"Action":"sts:AssumeRole"}]}`

func deployTestApp(ctx *pulumi.Context, c *config.Config, api *apigatewayv2.Api) error {
	role, err := iam.NewRole(ctx, "role", &iam.RoleArgs{AssumeRolePolicy: pulumi.String(lambdaTrust)})
	if err != nil {
		return err
	}
	logs, err := cloudwatch.NewLogGroup(ctx, "logs", &cloudwatch.LogGroupArgs{RetentionInDays: pulumi.Int(7)})
	if err != nil {
		return err
	}
	policy, err := iam.NewRolePolicy(ctx, "policy", &iam.RolePolicyArgs{Role: role.Name, Policy: pulumi.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["logs:CreateLogStream","logs:PutLogEvents"],"Resource":%q}]}`, pulumi.Sprintf("%s:*", logs.Arn))})
	if err != nil {
		return err
	}
	handler, err := lambda.NewFunction(ctx, "handler", &lambda.FunctionArgs{Code: pulumi.NewFileArchive(c.Require("archive")), Role: role.Arn, Handler: pulumi.String("bootstrap"), Runtime: pulumi.String("provided.al2023"), Architectures: pulumi.StringArray{pulumi.String("arm64")}, MemorySize: pulumi.Int(128), Timeout: pulumi.Int(10), LoggingConfig: &lambda.FunctionLoggingConfigArgs{LogFormat: pulumi.String("Text"), LogGroup: logs.Name}}, pulumi.DependsOn([]pulumi.Resource{policy}))
	if err != nil {
		return err
	}
	integration, err := apigatewayv2.NewIntegration(ctx, "integration", &apigatewayv2.IntegrationArgs{ApiId: api.ID(), IntegrationType: pulumi.String("AWS_PROXY"), IntegrationUri: handler.Arn, IntegrationMethod: pulumi.String("POST"), PayloadFormatVersion: pulumi.String("2.0")})
	if err != nil {
		return err
	}
	for _, name := range []string{"greeting", "health"} {
		if err := functionRoute(ctx, api, integration, handler, name, "GET", "/"+name, "NONE"); err != nil {
			return err
		}
	}
	ctx.Export("lambdaLogGroup", logs.Name)
	return nil
}

func functionRoute(ctx *pulumi.Context, api *apigatewayv2.Api, integration *apigatewayv2.Integration, handler *lambda.Function, name, method, path, auth string) error {
	_, err := apigatewayv2.NewRoute(ctx, name+"Route", &apigatewayv2.RouteArgs{ApiId: api.ID(), RouteKey: pulumi.String(method + " " + path), AuthorizationType: pulumi.String(auth), Target: pulumi.Sprintf("integrations/%s", integration.ID())})
	if err != nil {
		return err
	}
	_, err = lambda.NewPermission(ctx, name+"Permission", &lambda.PermissionArgs{Action: pulumi.String("lambda:InvokeFunction"), Function: handler.Name, Principal: pulumi.String("apigateway.amazonaws.com"), SourceArn: pulumi.Sprintf("%s/$default/%s%s", api.ExecutionArn, method, permissionPath(path))})
	return err
}
