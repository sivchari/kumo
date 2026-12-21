package cloudfront

import (
	"context"
	"testing"
)

// associationRequest is a distribution whose default behavior, and when
// ordered is set one ordered behavior, run the given functions.
func associationRequest(callerRef string, def, ordered []FunctionAssociationXML) *CreateDistributionRequest {
	behavior := func(assocs []FunctionAssociationXML) DefaultCacheBehaviorXML {
		b := DefaultCacheBehaviorXML{TargetOriginID: "o"}
		if assocs != nil {
			b.FunctionAssociations = &FunctionAssociationsXML{Quantity: len(assocs), Items: &FunctionAssociationItemsXML{FunctionAssociations: assocs}}
		}

		return b
	}

	req := &CreateDistributionRequest{
		CallerReference:      callerRef,
		Origins:              &OriginsXML{Quantity: 1, Items: &OriginList{Origin: []OriginXML{{ID: "o", DomainName: oacTestPlainDomain}}}},
		DefaultCacheBehavior: new(behavior(def)),
	}

	if ordered != nil {
		req.CacheBehaviors = &CacheBehaviorsXML{Quantity: 1, Items: []CacheBehaviorXML{{PathPattern: pathAPI, DefaultCacheBehaviorXML: behavior(ordered)}}}
	}

	return req
}

func publishTestFunction(t *testing.T, s *MemoryStorage, name string) *Function {
	t.Helper()

	created := createTestFunction(t, s, name)

	published, err := s.PublishFunction(context.Background(), name, created.Stages[FunctionStageDevelopment].ETag)
	if err != nil {
		t.Fatalf("PublishFunction: %v", err)
	}

	return published
}

func TestCreateDistribution_FunctionAssociationsInvalid(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()
	live := publishTestFunction(t, s, "live")
	unpublished := createTestFunction(t, s, "unpublished")

	cases := map[string][]FunctionAssociationXML{
		"unpublished function": {{FunctionARN: unpublished.ARN, EventType: eventTypeViewerRequest}},
		"missing function":     {{FunctionARN: "arn:aws:cloudfront::000000000000:function/missing", EventType: eventTypeViewerRequest}},
		"origin event type":    {{FunctionARN: live.ARN, EventType: "origin-request"}},
		"duplicate event type": {{FunctionARN: live.ARN, EventType: eventTypeViewerRequest}, {FunctionARN: live.ARN, EventType: eventTypeViewerRequest}},
	}

	for name, assocs := range cases {
		if _, err := s.CreateDistribution(ctx, associationRequest("default-"+name, assocs, nil)); err == nil || errorCode(t, err) != errInvalidFunctionAssociation {
			t.Errorf("%s on the default behavior: err = %v, want InvalidFunctionAssociation", name, err)
		}

		if _, err := s.CreateDistribution(ctx, associationRequest("ordered-"+name, nil, assocs)); err == nil || errorCode(t, err) != errInvalidFunctionAssociation {
			t.Errorf("%s on an ordered behavior: err = %v, want InvalidFunctionAssociation", name, err)
		}
	}
}

func TestFunctionAssociations_StatusAndInUse(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()
	request := publishTestFunction(t, s, "request")
	response := publishTestFunction(t, s, "response")

	dist, err := s.CreateDistribution(ctx, associationRequest("in-use",
		[]FunctionAssociationXML{{FunctionARN: request.ARN, EventType: eventTypeViewerRequest}},
		[]FunctionAssociationXML{{FunctionARN: response.ARN, EventType: eventTypeViewerResponse}},
	))
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	if got := dist.DistributionConfig.DefaultCacheBehavior.FunctionAssociations; len(got) != 1 || got[0] != (FunctionAssociation{FunctionARN: request.ARN, EventType: eventTypeViewerRequest}) {
		t.Errorf("default behavior associations = %+v", got)
	}

	for _, name := range []string{"request", "response"} {
		fn, err := s.DescribeFunction(ctx, name, FunctionStageLive)
		if err != nil {
			t.Fatalf("DescribeFunction(%s): %v", name, err)
		}

		if fn.Status != functionStatusDeployed {
			t.Errorf("%s status = %q, want %q", name, fn.Status, functionStatusDeployed)
		}

		if err := s.DeleteFunction(ctx, name, fn.Stages[FunctionStageDevelopment].ETag); err == nil || errorCode(t, err) != errFunctionInUse {
			t.Errorf("DeleteFunction(%s) while associated: err = %v, want FunctionInUse", name, err)
		}
	}

	if err := s.DeleteDistribution(ctx, dist.ID, dist.ETag); err != nil {
		t.Fatalf("DeleteDistribution: %v", err)
	}

	fn, err := s.DescribeFunction(ctx, "request", FunctionStageDevelopment)
	if err != nil {
		t.Fatalf("DescribeFunction: %v", err)
	}

	if fn.Status != functionStatusUnassociated {
		t.Errorf("status after the distribution is gone = %q, want %q", fn.Status, functionStatusUnassociated)
	}

	if err := s.DeleteFunction(ctx, "request", fn.Stages[FunctionStageDevelopment].ETag); err != nil {
		t.Errorf("DeleteFunction after the distribution is gone: %v", err)
	}
}
