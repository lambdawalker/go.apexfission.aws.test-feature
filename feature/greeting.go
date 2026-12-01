// Package feature provides a small greeting feature for exercising deployment.
package feature

import "strings"

func Greeting(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "world"
	}
	return "Hello, " + name + "!"
}
