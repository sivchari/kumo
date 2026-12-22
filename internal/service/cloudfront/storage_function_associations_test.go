package cloudfront

import (
	"context"
	"encoding/json"
	"testing"
)

// associationRequest is a distribution whose default behavior, and when
// ordered is set one ordered behavior, run the given functions.
func associationRequest(callerRef string, def, ordered []FunctionAssociationXML) *CreateDistributionRequest {
	behavior := func(assocs []FunctionAssociationXML) DefaultCacheBehaviorXML {
		b := DefaultCacheBehaviorXML{TargetOriginID: "o"}
		if assocs != nil {
			b.FunctionAssociations = &FunctionAssociationsXML{Quantity: new(len(assocs)), Items: &FunctionAssociationItemsXML{FunctionAssociations: assocs}}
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

func functionStatus(t *testing.T, s *MemoryStorage, name string) string {
	t.Helper()

	fn, err := s.DescribeFunction(context.Background(), name, FunctionStageDevelopment)
	if err != nil {
		t.Fatalf("DescribeFunction(%s): %v", name, err)
	}

	return fn.Status
}

func TestUpdateDistribution_FunctionAssociations(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()
	first := publishTestFunction(t, s, "first")
	second := publishTestFunction(t, s, "second")

	dist, err := s.CreateDistribution(ctx, associationRequest("update", []FunctionAssociationXML{{FunctionARN: first.ARN, EventType: eventTypeViewerRequest}}, nil))
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	replaced := []FunctionAssociationXML{{FunctionARN: second.ARN, EventType: eventTypeViewerRequest}}

	dist, err = s.UpdateDistribution(ctx, dist.ID, associationRequest("update", replaced, nil), dist.ETag)
	if err != nil {
		t.Fatalf("UpdateDistribution replacing the function: %v", err)
	}

	if got := functionStatus(t, s, "first"); got != functionStatusUnassociated {
		t.Errorf("replaced function status = %q, want %q", got, functionStatusUnassociated)
	}

	if got := functionStatus(t, s, "second"); got != functionStatusDeployed {
		t.Errorf("new function status = %q, want %q", got, functionStatusDeployed)
	}

	rejected := []FunctionAssociationXML{{FunctionARN: first.ARN, EventType: "origin-request"}}
	if _, err := s.UpdateDistribution(ctx, dist.ID, associationRequest("update", rejected, nil), dist.ETag); err == nil || errorCode(t, err) != errInvalidFunctionAssociation {
		t.Fatalf("UpdateDistribution with origin-request: err = %v, want InvalidFunctionAssociation", err)
	}

	kept, err := s.GetDistribution(ctx, dist.ID)
	if err != nil {
		t.Fatalf("GetDistribution: %v", err)
	}

	if kept.ETag != dist.ETag {
		t.Errorf("a rejected update changed the ETag from %s to %s", dist.ETag, kept.ETag)
	}

	if got := kept.DistributionConfig.DefaultCacheBehavior.FunctionAssociations; len(got) != 1 || got[0].FunctionARN != second.ARN {
		t.Errorf("associations after a rejected update = %+v, want the second function", got)
	}

	if _, err := s.UpdateDistribution(ctx, dist.ID, associationRequest("update", nil, nil), dist.ETag); err != nil {
		t.Fatalf("UpdateDistribution removing the association: %v", err)
	}

	if got := functionStatus(t, s, "second"); got != functionStatusUnassociated {
		t.Errorf("status after the association is removed = %q, want %q", got, functionStatusUnassociated)
	}
}

// quantityCase breaks a valid request's association Quantity in one way.
type quantityCase struct {
	mutate func(*CreateDistributionRequest)
	want   string
}

func quantityCases() map[string]quantityCase {
	return map[string]quantityCase{
		"default quantity without items": {
			mutate: func(r *CreateDistributionRequest) {
				r.DefaultCacheBehavior.FunctionAssociations = &FunctionAssociationsXML{Quantity: new(1)}
			},
			want: errInconsistentQuantities,
		},
		"default items with quantity 0": {
			mutate: func(r *CreateDistributionRequest) {
				r.DefaultCacheBehavior.FunctionAssociations.Quantity = new(0)
			},
			want: errInconsistentQuantities,
		},
		"ordered items with quantity 2": {
			mutate: func(r *CreateDistributionRequest) {
				r.CacheBehaviors.Items[0].FunctionAssociations.Quantity = new(2)
			},
			want: errInconsistentQuantities,
		},
		"default without quantity": {
			mutate: func(r *CreateDistributionRequest) {
				r.DefaultCacheBehavior.FunctionAssociations = &FunctionAssociationsXML{}
			},
			want: errInvalidArgument,
		},
		"ordered items without quantity": {
			mutate: func(r *CreateDistributionRequest) {
				r.CacheBehaviors.Items[0].FunctionAssociations.Quantity = nil
			},
			want: errInvalidArgument,
		},
	}
}

func TestFunctionAssociations_InconsistentQuantities(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()
	live := publishTestFunction(t, s, "live")
	one := []FunctionAssociationXML{{FunctionARN: live.ARN, EventType: eventTypeViewerRequest}}

	cases := quantityCases()

	dist, err := s.CreateDistribution(ctx, associationRequest("quantities", one, one))
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	for name, tc := range cases {
		create := associationRequest("quantities-"+name, one, one)
		tc.mutate(create)

		if _, err := s.CreateDistribution(ctx, create); err == nil || errorCode(t, err) != tc.want {
			t.Errorf("CreateDistribution, %s: err = %v, want %s", name, err, tc.want)
		}

		update := associationRequest("quantities", one, one)
		tc.mutate(update)

		if _, err := s.UpdateDistribution(ctx, dist.ID, update, dist.ETag); err == nil || errorCode(t, err) != tc.want {
			t.Errorf("UpdateDistribution, %s: err = %v, want %s", name, err, tc.want)
		}
	}
}

func TestFunctionAssociations_Snapshot(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()
	fn := publishTestFunction(t, s, "kept")

	dist, err := s.CreateDistribution(ctx, associationRequest("snapshot", nil, []FunctionAssociationXML{{FunctionARN: fn.ARN, EventType: eventTypeViewerResponse}}))
	if err != nil {
		t.Fatalf("CreateDistribution: %v", err)
	}

	data, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	restored := NewMemoryStorage()
	if err := json.Unmarshal(data, restored); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	got, err := restored.GetDistribution(ctx, dist.ID)
	if err != nil {
		t.Fatalf("GetDistribution after restore: %v", err)
	}

	if assocs := got.DistributionConfig.CacheBehaviors.Items[0].FunctionAssociations; len(assocs) != 1 || assocs[0] != (FunctionAssociation{FunctionARN: fn.ARN, EventType: eventTypeViewerResponse}) {
		t.Errorf("ordered behavior associations after restore = %+v", assocs)
	}

	if status := functionStatus(t, restored, "kept"); status != functionStatusDeployed {
		t.Errorf("status after restore = %q, want %q", status, functionStatusDeployed)
	}

	if err := restored.DeleteFunction(ctx, "kept", fn.Stages[FunctionStageDevelopment].ETag); err == nil || errorCode(t, err) != errFunctionInUse {
		t.Errorf("DeleteFunction after restore: err = %v, want FunctionInUse", err)
	}
}
