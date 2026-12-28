package cloudfront

import "testing"

// The edge reads a distribution without the storage lock while another request
// updates it, which the race detector sees if the update writes to the value
// already handed out.
func TestUpdateDistribution_LeavesHandedOutValue(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()
	request := &CreateDistributionRequest{
		CallerReference:      "race",
		Origins:              &OriginsXML{Quantity: 1, Items: &OriginList{Origin: []OriginXML{{ID: "origin", DomainName: "example.com"}}}},
		DefaultCacheBehavior: &DefaultCacheBehaviorXML{TargetOriginID: "origin"},
	}

	created, err := storage.CreateDistribution(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}

	etag := created.ETag
	read := make(chan string)

	go func() { read <- created.ETag + created.DistributionConfig.Comment }()

	changed := *request
	changed.Comment = "changed"

	if _, err := storage.UpdateDistribution(t.Context(), created.ID, &changed, etag); err != nil {
		t.Fatal(err)
	}

	<-read

	if created.ETag != etag {
		t.Error("the update wrote to the distribution returned by Create")
	}
}
