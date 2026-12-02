package main

import (
	"context"
	"log"
	"os"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/lambdawalker/go.apexfission.aws.test-feature/testapp"
	"github.com/lambdawalker/go.infra.composer/adapters/awsdiscovery/registry"
	"github.com/lambdawalker/go.infra.composer/discovery"
)

func main() {
	var store discovery.Store
	if table := os.Getenv("DISCOVERY_TABLE"); table != "" {
		cfg, err := config.LoadDefaultConfig(context.Background())
		if err != nil {
			log.Fatal("load AWS configuration for discovery")
		}
		store = registry.Store{DB: dynamodb.NewFromConfig(cfg), Table: table}
	}
	lambda.StartHandler(newHandler(store))
}

func newHandler(store discovery.Store) lambda.Handler {
	return lambda.NewHandler(func(ctx context.Context, event events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
		if store != nil {
			return registry.Handle(ctx, event, store), nil
		}
		return testapp.Handle(event), nil
	})
}
