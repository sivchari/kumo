//go:build integration

package integration

import (
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/sivchari/golden"
)

// It does not run in parallel, so that no other test creates or deletes a zone
// while it counts them.
func TestRoute53_GetHostedZoneCount(t *testing.T) {
	client := newRoute53Client(t)

	count := func() int64 {
		t.Helper()

		out, err := client.GetHostedZoneCount(t.Context(), &route53.GetHostedZoneCountInput{})
		if err != nil {
			t.Fatal(err)
		}

		var listed int64

		pages := route53.NewListHostedZonesPaginator(client, &route53.ListHostedZonesInput{})
		for pages.HasMorePages() {
			page, err := pages.NextPage(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			listed += int64(len(page.HostedZones))
		}

		if got := aws.ToInt64(out.HostedZoneCount); got != listed {
			t.Errorf("HostedZoneCount = %d, %d zones are listed", got, listed)
		}

		return aws.ToInt64(out.HostedZoneCount)
	}

	before := count()

	createZone(t, client, "r53-count.example", nil)
	createZone(t, client, "r53-count.internal", testVPC("vpc-r53-count"))

	if after := count(); after != before+2 {
		t.Errorf("count after two zones = %d, want %d", after, before+2)
	}

	out := decodeCLIJSON(t, runCLI(t, "route53", "get-hosted-zone-count"))
	if got, _ := out["HostedZoneCount"].(float64); int64(got) != before+2 {
		t.Errorf("get-hosted-zone-count = %v, want %d", out["HostedZoneCount"], before+2)
	}
}

func TestRoute53_ListTagsForResources(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()
	tagged := bareZoneID(createZone(t, client, "r53-tag-sets.example", nil))
	bare := bareZoneID(createZone(t, client, "r53-tag-sets-bare.example", nil))

	if _, err := client.ChangeTagsForResource(ctx, &route53.ChangeTagsForResourceInput{
		ResourceType: types.TagResourceTypeHostedzone, ResourceId: aws.String(tagged),
		AddTags: []types.Tag{{Key: aws.String("Team"), Value: aws.String("dns")}},
	}); err != nil {
		t.Fatal(err)
	}

	list := func(ids ...string) (*route53.ListTagsForResourcesOutput, error) {
		return client.ListTagsForResources(ctx, &route53.ListTagsForResourcesInput{
			ResourceType: types.TagResourceTypeHostedzone, ResourceIds: ids,
		})
	}

	out, err := list(tagged, bare)
	if err != nil {
		t.Fatal(err)
	}

	var ids []string
	for _, set := range out.ResourceTagSets {
		ids = append(ids, aws.ToString(set.ResourceId))
	}

	if want := []string{tagged, bare}; !slices.Equal(ids, want) {
		t.Errorf("ResourceIds = %q, want %q", ids, want)
	}

	golden.New(t, golden.WithIgnoreOrder(false), golden.WithIgnoreFields("ResourceId", "ResultMetadata")).Assert(t.Name(), out)

	_, unknown := list(tagged, "ZMISSING")
	_, tooMany := list(slices.Repeat([]string{tagged}, 11)...)
	_, none := list([]string{}...)

	for name, got := range map[string]struct {
		err  error
		code string
	}{
		"an unknown zone": {unknown, "NoSuchHostedZone"},
		"eleven zones":    {tooMany, "InvalidInput"},
		"no zones":        {none, "InvalidInput"},
	} {
		if refusal := route53RefusalOf(t, got.err); refusal.Code != got.code {
			t.Errorf("%s = %+v, want %s", name, refusal, got.code)
		}
	}

	listed := decodeCLIJSON(t, runCLI(t, "route53", "list-tags-for-resources",
		"--resource-type", "hostedzone", "--resource-ids", tagged+","+bare))
	if sets, _ := listed["ResourceTagSets"].([]any); len(sets) != 2 {
		t.Errorf("list-tags-for-resources listed %v", listed["ResourceTagSets"])
	}
}
