package main

import (
	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/lambdawalker/go.apexfission.aws.test-feature/testapp"
)

func main() { lambda.StartHandler(newHandler()) }

func newHandler() lambda.Handler {
	return lambda.NewHandler(func(event events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
		return testapp.Handle(event), nil
	})
}
