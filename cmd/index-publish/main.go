package main

import (
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/lambdawalker/go.apexfission.aws.test-feature/internal/indexapi"
	"github.com/lambdawalker/go.apexfission.aws.test-feature/internal/indexruntime"
)

func main() { lambda.StartHandler(indexapi.Publish(indexruntime.Store())) }
