package awsname

import "strings"

// lambdaARNNameIndex is where the function name starts in
// arn:partition:lambda:region:account:function:name[:qualifier].
const lambdaARNNameIndex = 6

// LambdaFunctionName returns the FunctionName that addresses what a Lambda
// function ARN points at: the function name, followed by ":qualifier" when the
// ARN has one. Anything but a function ARN is returned as it is, since the
// Lambda API accepts names and partial ARNs itself.
func LambdaFunctionName(arnOrName string) string {
	parts := strings.Split(arnOrName, ":")
	if len(parts) <= lambdaARNNameIndex || parts[0] != "arn" || parts[5] != "function" {
		return arnOrName
	}

	return strings.Join(parts[lambdaARNNameIndex:], ":")
}
