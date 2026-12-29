package ec2

import (
	"net/url"
	"reflect"
	"testing"
)

// The indexes of a form are the client's numbers: they order the entries and
// nothing else.
func TestParseTagSpecifications_ClientIndexes(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		tagKeys map[string]string
		want    []Tag
	}{
		"index zero": {
			tagKeys: map[string]string{"Tag.0.Key": "a"},
			want:    []Tag{{Key: "a"}},
		},
		"indexes far apart": {
			tagKeys: map[string]string{"Tag.1000000.Key": "b", "Tag.3.Key": "a"},
			want:    []Tag{{Key: "a"}, {Key: "b"}},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			form := url.Values{"TagSpecification.0.ResourceType": {"vpc"}}
			for key, value := range tt.tagKeys {
				form.Set("TagSpecification.0."+key, value)
			}

			got := parseTagSpecificationsForResourceType(form, "vpc")
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %d tags, starting %v; want %v", len(got), got[:min(len(got), 3)], tt.want)
			}
		})
	}
}
