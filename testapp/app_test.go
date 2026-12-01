package testapp

import (
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func TestGreetingAPI(t *testing.T) {
	request := events.APIGatewayV2HTTPRequest{RouteKey: "GET /greeting", QueryStringParameters: map[string]string{"name": "lion"}}
	if got := Handle(request); got.StatusCode != 200 || got.Body != `{"message":"Hello, lion!"}` {
		t.Fatalf("greeting = %+v", got)
	}
	if got := Handle(events.APIGatewayV2HTTPRequest{RouteKey: "GET /health"}); got.StatusCode != 200 {
		t.Fatalf("health = %+v", got)
	}
}
