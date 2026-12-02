package main

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/lambdawalker/go.infra.composer/discovery"
)

// Exercise the actual Lambda adapter's signature validation and event serialization.
func TestLambdaHandlerRuntime(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		store            discovery.Store
	}{
		{"index", "/v1/environments", `{"schemaVersion":1,"environments":[]}`, emptyDirectory{}},
		{"health", "/health", `{"status":"ok"}`, nil},
		{"greeting", "/greeting", `{"message":"Hello, lion!"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := events.APIGatewayV2HTTPRequest{Version: "2.0", RawPath: tc.path, RouteKey: "GET " + tc.path,
				QueryStringParameters: map[string]string{"name": "lion"},
				RequestContext:        events.APIGatewayV2HTTPRequestContext{HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{Method: "GET", Path: tc.path}}}
			payload, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := newHandler(tc.store).Invoke(t.Context(), payload)
			if err != nil {
				t.Fatalf("Lambda runtime rejected handler: %v", err)
			}
			var response events.APIGatewayV2HTTPResponse
			if err := json.Unmarshal(raw, &response); err != nil {
				t.Fatal(err)
			}
			var got, want any
			if json.Unmarshal([]byte(response.Body), &got) != nil || json.Unmarshal([]byte(tc.body), &want) != nil {
				t.Fatalf("invalid response body: %s", response.Body)
			}
			if response.StatusCode != 200 || !reflect.DeepEqual(got, want) {
				t.Fatalf("response = %+v", response)
			}
		})
	}
}

type emptyDirectory struct{ discovery.Store }

func (emptyDirectory) List(context.Context) ([]discovery.Entry, error) { return nil, nil }
