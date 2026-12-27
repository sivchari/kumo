package server

import "testing"

// SNS and S3 deliver through lambdaAsyncInvoker, which has to pass the
// qualifier of an ARN on: a qualifier that names nothing is an error.
func TestLambdaAsyncInvoker_PassesTheQualifierOn(t *testing.T) {
	t.Parallel()

	const arn = "arn:aws:lambda:us-east-1:000000000000:function:f"

	w := newWiredServices(t)
	w.createFunction(t, "f")

	if err := w.invoker.InvokeAsync(t.Context(), arn+":ghost", []byte(`{}`)); err == nil {
		t.Error("InvokeAsync of a qualifier that does not exist succeeded")
	}

	if err := w.invoker.InvokeAsync(t.Context(), arn, []byte(`{}`)); err != nil {
		t.Errorf("InvokeAsync: %v", err)
	}
}
