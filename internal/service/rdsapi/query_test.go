package rdsapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// List members are numbered in the request and keep that order, which is not the
// order of the numbers as text nor that of a map.
func TestReadQueryRequest_ListMembersKeepTheirOrder(t *testing.T) {
	t.Parallel()

	const members = 11

	fields := make([]string, 0, members)
	for i := 1; i <= members; i++ {
		fields = append(fields, fmt.Sprintf(`"Tags.Tag.%d.Key": "k%d"`, i, i))
	}

	body := "{" + strings.Join(fields, ",") + "}"
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))

	var got struct{ Tags []Tag }
	if err := ReadQueryRequest(req, &got); err != nil {
		t.Fatal(err)
	}

	if len(got.Tags) != members {
		t.Fatalf("tags = %+v, want %d", got.Tags, members)
	}

	for i, tag := range got.Tags {
		if want := fmt.Sprintf("k%d", i+1); tag.Key != want {
			t.Errorf("tag %d = %q, want %q", i, tag.Key, want)
		}
	}
}
