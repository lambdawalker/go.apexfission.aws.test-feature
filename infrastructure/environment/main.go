package main

import (
	"github.com/lambdawalker/go.apexfission.aws.test-feature/infrastructure/internal/stack"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func main() { pulumi.Run(stack.Run) }
