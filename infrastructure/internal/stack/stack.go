// Package stack provisions the greeting environment.
package stack

import (
	"fmt"

	"github.com/lambdawalker/go.infra.composer/standardindex/customdomain"

	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/apigatewayv2"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/cloudwatch"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/iam"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/lambda"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

type component struct{ pulumi.ResourceState }

// The original stack registered each provider resource at the stack root.
func (g *component) child() pulumi.ResourceOption {
	return pulumi.Composite(pulumi.Parent(g), pulumi.Aliases([]pulumi.Alias{{NoParent: pulumi.Bool(true)}}))
}

// Run provisions the greeting API and optional custom domain.
func Run(ctx *pulumi.Context) error {
	c := config.New(ctx, "")
	domain, err := customdomain.ReadSettings(c)
	if err != nil {
		return err
	}
	feature, app := &component{}, &component{}
	if err := ctx.RegisterComponentResource("apexfission:greeting:Feature", "greeting", feature); err != nil {
		return err
	}
	if err := ctx.RegisterComponentResource("apexfission:greeting:TestApp", "test-app", app); err != nil {
		return err
	}
	api, err := apigatewayv2.NewApi(ctx, "api", &apigatewayv2.ApiArgs{Description: pulumi.String("Serves the greeting and environment health endpoints."), ProtocolType: pulumi.String("HTTP")}, app.child())
	if err != nil {
		return err
	}
	apiLogs, err := cloudwatch.NewLogGroup(ctx, "apiLogs", &cloudwatch.LogGroupArgs{RetentionInDays: pulumi.Int(7)}, app.child())
	if err != nil {
		return err
	}
	stage, err := apigatewayv2.NewStage(ctx, "stage", &apigatewayv2.StageArgs{
		ApiId: api.ID(), Name: pulumi.String("$default"), AutoDeploy: pulumi.Bool(true),
		DefaultRouteSettings: &apigatewayv2.StageDefaultRouteSettingsArgs{ThrottlingRateLimit: pulumi.Float64(5), ThrottlingBurstLimit: pulumi.Int(10)},
		AccessLogSettings:    &apigatewayv2.StageAccessLogSettingsArgs{DestinationArn: apiLogs.Arn, Format: pulumi.String(`{"requestId":"$context.requestId","routeKey":"$context.routeKey","status":"$context.status","integrationError":"$context.integrationErrorMessage"}`)},
	}, app.child())
	if err != nil {
		return err
	}
	err = deployTestApp(ctx, c, api, feature, app)
	if err != nil {
		return err
	}
	endpoint := api.ApiEndpoint
	if domain.Provider != "" {
		endpoint, err = customdomain.Attach(ctx, domain, api, stage, customdomain.Metadata{}, app.child())
		if err != nil {
			return fmt.Errorf("configure domain: %w", err)
		}
	}
	ctx.Export("apiLogGroup", apiLogs.Name)
	ctx.Export("testAppURL", endpoint)
	return ctx.RegisterResourceOutputs(app, pulumi.Map{"testAppURL": endpoint})
}

const lambdaTrust = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"lambda.amazonaws.com"},"Action":"sts:AssumeRole"}]}`

func deployTestApp(ctx *pulumi.Context, c *config.Config, api *apigatewayv2.Api, feature, app *component) error {
	role, err := iam.NewRole(ctx, "role", &iam.RoleArgs{Description: pulumi.String("Allows the greeting handler to write its application logs."), AssumeRolePolicy: pulumi.String(lambdaTrust)}, feature.child())
	if err != nil {
		return err
	}
	logs, err := cloudwatch.NewLogGroup(ctx, "logs", &cloudwatch.LogGroupArgs{RetentionInDays: pulumi.Int(7)}, feature.child())
	if err != nil {
		return err
	}
	policy, err := iam.NewRolePolicy(ctx, "policy", &iam.RolePolicyArgs{Role: role.Name, Policy: pulumi.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["logs:CreateLogStream","logs:PutLogEvents"],"Resource":%q}]}`, pulumi.Sprintf("%s:*", logs.Arn))}, feature.child())
	if err != nil {
		return err
	}
	handler, err := lambda.NewFunction(ctx, "handler", &lambda.FunctionArgs{Description: pulumi.String("Returns greetings and responds to environment readiness checks."), Code: pulumi.NewFileArchive(c.Require("archive")), Role: role.Arn, Handler: pulumi.String("bootstrap"), Runtime: pulumi.String("provided.al2023"), Architectures: pulumi.StringArray{pulumi.String("arm64")}, MemorySize: pulumi.Int(128), Timeout: pulumi.Int(10), LoggingConfig: &lambda.FunctionLoggingConfigArgs{LogFormat: pulumi.String("Text"), LogGroup: logs.Name}}, feature.child(), pulumi.DependsOn([]pulumi.Resource{policy}))
	if err != nil {
		return err
	}
	integration, err := apigatewayv2.NewIntegration(ctx, "integration", &apigatewayv2.IntegrationArgs{ApiId: api.ID(), IntegrationType: pulumi.String("AWS_PROXY"), IntegrationUri: handler.Arn, IntegrationMethod: pulumi.String("POST"), PayloadFormatVersion: pulumi.String("2.0")}, app.child())
	if err != nil {
		return err
	}
	for _, name := range []string{"greeting", "health"} {
		if err := functionRoute(ctx, api, integration, handler, feature, app, name, "GET", "/"+name, "NONE"); err != nil {
			return err
		}
	}
	ctx.Export("lambdaLogGroup", logs.Name)
	return ctx.RegisterResourceOutputs(feature, pulumi.Map{"handlerArn": handler.Arn})
}

func functionRoute(ctx *pulumi.Context, api *apigatewayv2.Api, integration *apigatewayv2.Integration, handler *lambda.Function, feature, app *component, name, method, path, auth string) error {
	_, err := apigatewayv2.NewRoute(ctx, name+"Route", &apigatewayv2.RouteArgs{ApiId: api.ID(), RouteKey: pulumi.String(method + " " + path), AuthorizationType: pulumi.String(auth), Target: pulumi.Sprintf("integrations/%s", integration.ID())}, app.child())
	if err != nil {
		return err
	}
	_, err = lambda.NewPermission(ctx, name+"Permission", &lambda.PermissionArgs{Action: pulumi.String("lambda:InvokeFunction"), Function: handler.Name, Principal: pulumi.String("apigateway.amazonaws.com"), SourceArn: pulumi.Sprintf("%s/$default/%s%s", api.ExecutionArn, method, path)}, feature.child())
	return err
}
