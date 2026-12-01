// Package testapp exposes the greeting feature as an API Gateway test application.
package testapp

import (
	"encoding/json"
	"net/http"

	"github.com/aws/aws-lambda-go/events"
	"github.com/lambdawalker/go.apexfission.aws.test-feature/feature"
)

func Handle(event events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	switch event.RouteKey {
	case "GET /health":
		return response(http.StatusOK, map[string]string{"status": "ok"})
	case "GET /greeting":
		return response(http.StatusOK, map[string]string{"message": feature.Greeting(event.QueryStringParameters["name"])})
	default:
		return response(http.StatusNotFound, map[string]string{"error": "not found"})
	}
}

func response(status int, body map[string]string) events.APIGatewayV2HTTPResponse {
	encoded, _ := json.Marshal(body)
	return events.APIGatewayV2HTTPResponse{StatusCode: status, Body: string(encoded),
		Headers: map[string]string{"Content-Type": "application/json", "Cache-Control": "no-store"}}
}
