package s3

import (
	"slices"
	"testing"
	"testing/synctest"
)

// The clock of a bubble stands still, so every upload is started at the same
// instant.
func TestListMultipartUploads_InOrderOfInitiation(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		const bucket, key, count = "uploads", "report", 20

		store := NewMemoryStorage()
		if err := store.CreateBucket(t.Context(), bucket); err != nil {
			t.Fatalf("CreateBucket: %v", err)
		}

		want := make([]string, 0, count)

		for range count {
			upload, err := store.CreateMultipartUpload(t.Context(), bucket, key, nil)
			if err != nil {
				t.Fatalf("CreateMultipartUpload: %v", err)
			}

			want = append(want, upload.UploadID)
		}

		all, err := store.ListMultipartUploads(t.Context(), bucket, "", fetchAllEntries)
		if err != nil {
			t.Fatalf("ListMultipartUploads: %v", err)
		}

		// Page one by one, following the markers.
		var got []string

		query := uploadQuery{size: 1}

		for range count + 1 {
			page := uploadPage(all, query)
			for _, upload := range page.Uploads {
				got = append(got, upload.UploadID)
			}

			if !page.IsTruncated {
				break
			}

			query.keyMarker, query.uploadIDMarker = page.NextKeyMarker, page.NextUploadIDMarker
		}

		if !slices.Equal(got, want) {
			t.Errorf("uploads listed as %v, want the order they were started in %v", got, want)
		}

		for i := 1; i < len(all); i++ {
			if !all[i].Initiated.After(all[i-1].Initiated) {
				t.Errorf("Initiated of upload %d is not after that of the one before it", i)
			}
		}
	})
}
