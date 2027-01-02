//go:build integration

package integration

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/sivchari/golden"
)

// Identities and configuration sets are tagged by their ARNs.
func TestSESv2_Tags(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const (
		domain = "tags.sesv2.example.com"
		set    = "sesv2-tagged"
		arn    = "arn:aws:ses:us-east-1:000000000000:"
	)

	createSESv2Identity(t, client, domain)
	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{
		ConfigurationSetName: aws.String(set),
		Tags:                 []types.Tag{{Key: aws.String("made"), Value: aws.String("with")}},
	})

	for kind, resource := range map[string]string{"identity": arn + "identity/" + domain, "set": arn + "configuration-set/" + set} {
		if _, err := client.TagResource(ctx, &sesv2.TagResourceInput{
			ResourceArn: aws.String(resource),
			Tags: []types.Tag{
				{Key: aws.String("team"), Value: aws.String("mail")},
				{Key: aws.String("made"), Value: aws.String("again")},
				{Key: aws.String("dropped"), Value: aws.String("later")},
			},
		}); err != nil {
			t.Fatalf("%s: TagResource: %v", kind, err)
		}

		if _, err := client.UntagResource(ctx, &sesv2.UntagResourceInput{
			ResourceArn: aws.String(resource),
			TagKeys:     []string{"dropped"},
		}); err != nil {
			t.Fatalf("%s: UntagResource: %v", kind, err)
		}

		out, err := client.ListTagsForResource(ctx, &sesv2.ListTagsForResourceInput{ResourceArn: aws.String(resource)})
		if err != nil {
			t.Fatalf("%s: ListTagsForResource: %v", kind, err)
		}

		golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_"+kind, out)
	}

	if tags := getSESv2Identity(t, client, domain).Tags; len(tags) != 2 {
		t.Errorf("GetEmailIdentity tags = %d, want 2", len(tags))
	}

	_, err := client.ListTagsForResource(ctx, &sesv2.ListTagsForResourceInput{ResourceArn: aws.String(arn + "identity/missing." + domain)})
	assertAPIErrorCode(t, err, "NotFoundException")

	_, err = client.ListTagsForResource(ctx, &sesv2.ListTagsForResourceInput{ResourceArn: aws.String("not-an-arn")})
	assertAPIErrorCode(t, err, "BadRequestException")
}
