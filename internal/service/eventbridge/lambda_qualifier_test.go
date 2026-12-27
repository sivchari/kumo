package eventbridge

import "testing"

func TestDeliverToLambda_PassesTheQualifierOn(t *testing.T) {
	t.Parallel()

	invoker := &fakeFunctionInvoker{calls: make(chan deliveredCall, 1)}
	s := NewMemoryStorage()
	target := &Target{ID: "t", Arn: "arn:aws:lambda:us-east-1:000000000000:function:f:ghost"}

	if err := s.deliverToLambda(invoker, target, []byte(`{}`)); err != nil {
		t.Fatalf("deliverToLambda: %v", err)
	}

	if got := (<-invoker.calls).arn; got != target.Arn {
		t.Errorf("invoked %s, want %s", got, target.Arn)
	}
}
