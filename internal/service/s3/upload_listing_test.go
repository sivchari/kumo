package s3

import (
	"slices"
	"strings"
	"testing"
)

// listingUploads are sorted by key and then upload id, as storage returns them.
func listingUploads() []*MultipartUpload {
	return []*MultipartUpload{
		{Key: "a/1", UploadID: "u1"},
		{Key: "a/2", UploadID: "u2"},
		{Key: "b", UploadID: "u3"},
		{Key: "b", UploadID: "u4"},
		{Key: "c/d/1", UploadID: "u5"},
		{Key: "c/e", UploadID: "u6"},
		{Key: "f", UploadID: "u7"},
	}
}

// entriesOf names the uploads and then the common prefixes of a page.
func entriesOf(result *ListMultipartUploadsResult) []string {
	entries := make([]string, 0, len(result.Uploads)+len(result.CommonPrefixes))
	for _, upload := range result.Uploads {
		entries = append(entries, upload.Key+" "+upload.UploadID)
	}

	for _, prefix := range result.CommonPrefixes {
		entries = append(entries, "prefix "+prefix.Prefix)
	}

	return entries
}

var uploadPageTests = map[string]struct {
	query      uploadQuery
	want       []string
	truncated  bool
	nextKey    string
	nextUpload string
}{
	"no delimiter": {
		query: uploadQuery{size: 2},
		want:  []string{"a/1 u1", "a/2 u2"}, truncated: true, nextKey: "a/2", nextUpload: "u2",
	},
	"grouped": {
		query: uploadQuery{delimiter: "/", size: 10},
		want:  []string{"b u3", "b u4", "f u7", "prefix a/", "prefix c/"}, nextKey: "f", nextUpload: "u7",
	},
	"a prefix ends a truncated page": {
		query: uploadQuery{delimiter: "/", size: 1},
		want:  []string{"prefix a/"}, truncated: true, nextKey: "a/",
	},
	"after a prefix": {
		query: uploadQuery{delimiter: "/", keyMarker: "a/", size: 1},
		want:  []string{"b u3"}, truncated: true, nextKey: "b", nextUpload: "u3",
	},
	"between the uploads of a key": {
		query: uploadQuery{delimiter: "/", keyMarker: "b", uploadIDMarker: "u3", size: 2},
		want:  []string{"b u4", "prefix c/"}, truncated: true, nextKey: "c/",
	},
	"a marker inside a prefix leaves it out": {
		query: uploadQuery{delimiter: "/", keyMarker: "c/d/1", size: 10},
		want:  []string{"f u7"}, nextKey: "f", nextUpload: "u7",
	},
	"below a prefix": {
		query: uploadQuery{prefix: "c/", delimiter: "/", size: 10},
		want:  []string{"c/e u6", "prefix c/d/"}, nextKey: "c/e", nextUpload: "u6",
	},
	"past the last upload": {
		query: uploadQuery{delimiter: "1", size: 10, keyMarker: "f"},
		want:  []string{},
	},
	"only prefixes name no next marker": {
		query: uploadQuery{prefix: "c/d", delimiter: "/", size: 10},
		want:  []string{"prefix c/d/"},
	},
	"no entries asked for": {
		query: uploadQuery{delimiter: "/"},
		want:  []string{},
	},
}

func TestUploadPage(t *testing.T) {
	t.Parallel()

	for name, tt := range uploadPageTests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			all := slices.DeleteFunc(listingUploads(), func(u *MultipartUpload) bool {
				return !strings.HasPrefix(u.Key, tt.query.prefix)
			})

			result := uploadPage(all, tt.query)
			if got := entriesOf(&result); !slices.Equal(got, tt.want) {
				t.Errorf("entries = %q, want %q", got, tt.want)
			}

			if result.IsTruncated != tt.truncated {
				t.Errorf("IsTruncated = %t, want %t", result.IsTruncated, tt.truncated)
			}

			if result.NextKeyMarker != tt.nextKey || result.NextUploadIDMarker != tt.nextUpload {
				t.Errorf("next markers = %q %q, want %q %q",
					result.NextKeyMarker, result.NextUploadIDMarker, tt.nextKey, tt.nextUpload)
			}
		})
	}
}
