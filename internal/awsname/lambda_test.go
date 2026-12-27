package awsname

import "testing"

func TestLambdaFunctionName(t *testing.T) {
	t.Parallel()

	const (
		arn     = "arn:aws:lambda:us-east-1:000000000000:function:f"
		aliased = "f:live"
	)

	tests := []struct {
		in   string
		want string
	}{
		{in: "f", want: "f"},
		{in: aliased, want: aliased},
		{in: arn, want: "f"},
		{in: arn + ":live", want: aliased},
		{in: arn + ":$LATEST", want: "f:$LATEST"},
		{in: "arn:aws-cn:lambda:cn-north-1:000000000000:function:f:1", want: "f:1"},
		{in: "000000000000:function:f", want: "000000000000:function:f"},
		{in: "arn:aws:sqs:us-east-1:000000000000:q", want: "arn:aws:sqs:us-east-1:000000000000:q"},
		{in: "", want: ""},
	}

	for _, tt := range tests {
		if got := LambdaFunctionName(tt.in); got != tt.want {
			t.Errorf("LambdaFunctionName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
