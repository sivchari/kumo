//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// createKeyPair creates a key pair of the run, named after it so that runs do
// not collide, and returns its name, ID and fingerprint. The tags are set
// afterwards, as CreateKeyPair keeps none.
func (d *describeRun) createKeyPair(t *testing.T, alias, env string) (name, id, fingerprint string) {
	t.Helper()

	name = d.id + "-" + alias

	out, err := d.client.CreateKeyPair(t.Context(), &ec2.CreateKeyPairInput{KeyName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	id = d.add(out.KeyPairId, alias)

	t.Cleanup(func() {
		_, _ = d.client.DeleteKeyPair(context.Background(), &ec2.DeleteKeyPairInput{KeyPairId: aws.String(id)})
	})

	if _, err := d.client.CreateTags(t.Context(), &ec2.CreateTagsInput{
		Resources: []string{id},
		Tags:      d.tags(types.ResourceTypeKeyPair, alias, env)[0].Tags,
	}); err != nil {
		t.Fatal(err)
	}

	return name, id, aws.ToString(out.KeyFingerprint)
}

func TestEC2_DescribeKeyPairs_Filters(t *testing.T) {
	d := newDescribeRun(t)
	webName, webID, webFingerprint := d.createKeyPair(t, "web", "prod")
	batchName, _, _ := d.createKeyPair(t, "batch", "dev")

	cases := map[string][]types.Filter{
		"key-name":          {filter("key-name", webName)},
		"key-name wildcard": {filter("key-name", "*-batch")},
		"values are ORed":   {filter("key-name", webName, batchName)},
		"filters are ANDed": {filter("key-name", webName), filter("tag-value", "dev")},
		"key-pair-id":       {filter("key-pair-id", webID)},
		"fingerprint":       {filter("fingerprint", webFingerprint)},
		"tag:Name":          {filter("tag:Name", "batch")},
		"tag-key":           {filter("tag-key", "env")},
		"tag-value":         {filter("tag-value", "prod")},
	}

	got := d.selected(t, cases, func(filters []types.Filter) ([]string, error) {
		out, err := d.client.DescribeKeyPairs(t.Context(), &ec2.DescribeKeyPairsInput{Filters: filters})
		if err != nil {
			return nil, err
		}

		ids := make([]string, 0, len(out.KeyPairs))
		for _, kp := range out.KeyPairs {
			id := aws.ToString(kp.KeyPairId)
			ids = append(ids, id)

			// Golden files leave the names out, as they differ between runs.
			if want := d.id + "-" + d.aliases[id]; d.aliases[id] != "" && aws.ToString(kp.KeyName) != want {
				t.Errorf("KeyName = %q, want %q", aws.ToString(kp.KeyName), want)
			}
		}

		return ids, nil
	})

	golden.New(t).Assert(t.Name()+"_matches", got)
}

func TestEC2_DescribeKeyPairs_FilterErrors(t *testing.T) {
	client := newEC2Client(t)

	_, err := client.DescribeKeyPairs(t.Context(), &ec2.DescribeKeyPairsInput{
		Filters: []types.Filter{filter("key-type", "rsa")},
	})

	golden.New(t).Assert(t.Name()+"_unknown_filter", asEC2APIError(t, err))
}
