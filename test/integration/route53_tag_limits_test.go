//go:build integration

package integration

import (
	"strconv"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
)

// Tags belong to a resource that is there, and it takes ten of them.
func TestRoute53_TagRefusals(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()
	zoneID := bareZoneID(createZone(t, client, "r53-tag-limits.example", nil))

	tags := func(prefix string, n int) []types.Tag {
		out := make([]types.Tag, n)
		for i := range out {
			out[i] = types.Tag{Key: aws.String(prefix + strconv.Itoa(i)), Value: aws.String("v")}
		}

		return out
	}
	keys := make([]string, 11)

	for i := range keys {
		keys[i] = "k" + strconv.Itoa(i)
	}

	change := func(resourceType types.TagResourceType, id string, add []types.Tag, remove []string) error {
		_, err := client.ChangeTagsForResource(ctx, &route53.ChangeTagsForResourceInput{
			ResourceType: resourceType, ResourceId: aws.String(id), AddTags: add, RemoveTagKeys: remove,
		})

		return err
	}
	count := func() int {
		out, err := client.ListTagsForResource(ctx, &route53.ListTagsForResourceInput{
			ResourceType: types.TagResourceTypeHostedzone, ResourceId: aws.String(zoneID),
		})
		if err != nil {
			t.Fatal(err)
		}

		return len(out.ResourceTagSet.Tags)
	}

	if err := change(types.TagResourceTypeHostedzone, zoneID, tags("k", 6), nil); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name string
		err  error
		code string
	}{
		{"an unknown zone", change(types.TagResourceTypeHostedzone, "ZMISSING", tags("k", 1), nil), "NoSuchHostedZone"},
		{"a health check", change(types.TagResourceTypeHealthcheck, zoneID, tags("k", 1), nil), "NoSuchHealthCheck"},
		{"a health check source", change("healthchecksource", zoneID, tags("k", 1), nil), "NoSuchHealthCheckSource"},
		{"an unknown type", change("zone", zoneID, tags("k", 1), nil), "InvalidInput"},
		{"eleven added", change(types.TagResourceTypeHostedzone, zoneID, tags("k", 11), nil), "InvalidInput"},
		{"eleven removed", change(types.TagResourceTypeHostedzone, zoneID, nil, keys), "InvalidInput"},
		{"an eleventh tag", change(types.TagResourceTypeHostedzone, zoneID, tags("more", 5), nil), "InvalidInput"},
	} {
		if got := route53RefusalOf(t, tt.err); got.Code != tt.code {
			t.Errorf("%s = %+v, want %s", tt.name, got, tt.code)
		}
	}

	_, listUnknown := client.ListTagsForResource(ctx, &route53.ListTagsForResourceInput{
		ResourceType: types.TagResourceTypeHostedzone, ResourceId: aws.String("ZMISSING"),
	})
	if got, want := route53RefusalOf(t, listUnknown), (route53Refusal{Status: 404, Code: "NoSuchHostedZone"}); got != want {
		t.Errorf("list of an unknown zone = %+v, want %+v", got, want)
	}

	if got := count(); got != 6 {
		t.Errorf("tags after the refusals = %d, want 6", got)
	}

	// Ten tags fit, and a change may remove one to make room for another.
	if err := change(types.TagResourceTypeHostedzone, zoneID, tags("more", 4), nil); err != nil {
		t.Fatal(err)
	}

	if err := change(types.TagResourceTypeHostedzone, zoneID, tags("swap", 1), []string{"k0"}); err != nil {
		t.Fatal(err)
	}

	if got := count(); got != 10 {
		t.Errorf("tags = %d, want 10", got)
	}
}
