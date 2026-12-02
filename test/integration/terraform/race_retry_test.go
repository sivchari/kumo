//go:build integration

package terraform_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront/types"
)

// The AWS provider's SDK (aws-sdk-go-v2 / smithy-go) has a race that can make
// a request fail after the server has already served it. net/http checks the
// request body for trailing bytes in the write loop, after the response may
// have arrived. smithy-go's closed request body answers that check with
// io.EOF instead of a clean end, so the write loop fails, tears the TCP
// connection down under a response that is still being read, and the SDK
// replays the request on the "use of closed network connection" error. A local
// emulator answers in microseconds, so it hits this window; real AWS does not.
//
// The replay is harmful for calls that are not idempotent. CreateDistribution
// returns DistributionAlreadyExists for the reference the first attempt just
// stored, and an UpdateDistribution that already took effect returns
// InvalidIfMatchVersion for its stale ETag. Both are correct AWS behavior, so
// kumo stays as it is and the runner re-runs a step that failed this way.
//
// See https://github.com/aws/smithy-go/issues/719 and
// https://github.com/aws/smithy-go/issues/751. The fix is proposed in
// https://github.com/aws/smithy-go/pull/728, /741 and /752. Remove this file's
// retry once the provider ships a smithy-go that contains it.

// maxRaceRetries bounds how often a step is re-run after the race.
const maxRaceRetries = 2

// raceSignatures are the only failures the runner retries: the closed
// connection itself and the two replay errors it causes in CloudFront.
var raceSignatures = []*regexp.Regexp{
	regexp.MustCompile(`deserialization failed, failed to decode response body, .*use of closed network connection`),
	regexp.MustCompile(`CreateDistributionWithTags, .*DistributionAlreadyExists: A distribution with caller reference terraform-\d+ already exists`),
	regexp.MustCompile(`UpdateDistribution, .*InvalidIfMatchVersion`),
}

// replayedReference captures the caller reference of the distribution that the
// first attempt of a replayed create left behind in kumo.
var replayedReference = regexp.MustCompile(`DistributionAlreadyExists: A distribution with caller reference (terraform-\d+) already exists`)

const (
	cloudfrontRegion  = "us-east-1"
	cloudfrontTestKey = "test"
)

// raceSignature returns the retryable failure err matches, or "" if it is
// anything else.
func raceSignature(err error) string {
	if err == nil {
		return ""
	}

	for _, re := range raceSignatures {
		if m := re.FindString(err.Error()); m != "" {
			return m
		}
	}

	return ""
}

// retryOnRace runs op and re-runs it, up to maxRaceRetries times, while it
// fails with a raceSignatures failure. name says what op does, for the log.
//
// A replayed create leaves the first attempt's distribution in kumo with no
// state entry behind it, which would keep any policy it references in use. It
// is removed before the retry, so the re-run converges from the same state as
// a clean first run.
func retryOnRace(t *testing.T, name string, op func() error) error {
	t.Helper()

	err := op()

	for attempt := 1; attempt <= maxRaceRetries; attempt++ {
		signature := raceSignature(err)
		if signature == "" {
			return err
		}

		t.Logf("%s failed with the aws/smithy-go closed-connection race, retrying (%d/%d): %s",
			name, attempt, maxRaceRetries, signature)

		if m := replayedReference.FindStringSubmatch(err.Error()); m != nil {
			if rmErr := deleteDistributionByReference(context.Background(), m[1]); rmErr != nil {
				t.Logf("remove the distribution left by the replayed create (%s): %v", m[1], rmErr)
			}
		}

		err = op()
	}

	return err
}

// deleteDistributionByReference disables and deletes the distribution created
// with callerReference.
func deleteDistributionByReference(ctx context.Context, callerReference string) error {
	cfg, err := config.LoadDefaultConfig(ctx,
		config.WithRegion(cloudfrontRegion),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cloudfrontTestKey, cloudfrontTestKey, "")),
	)
	if err != nil {
		return fmt.Errorf("load aws config: %w", err)
	}

	client := cloudfront.NewFromConfig(cfg, func(o *cloudfront.Options) {
		o.BaseEndpoint = aws.String(awsEndpointURL())
	})

	id, err := findDistributionByReference(ctx, client, callerReference)
	if err != nil {
		return err
	}

	// The calls below go through the same SDK, so each one can hit the race
	// itself. Every attempt starts from a fresh read and skips what already
	// took effect.
	for range maxRaceRetries + 1 {
		err = disableAndDeleteDistribution(ctx, client, id)

		var gone *types.NoSuchDistribution
		if err == nil || errors.As(err, &gone) {
			return nil
		}
	}

	return err
}

// disableAndDeleteDistribution disables the distribution if it is enabled and
// deletes it.
func disableAndDeleteDistribution(ctx context.Context, client *cloudfront.Client, id string) error {
	got, err := client.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: aws.String(id)})
	if err != nil {
		return fmt.Errorf("get distribution config %s: %w", id, err)
	}

	etag := got.ETag

	if aws.ToBool(got.DistributionConfig.Enabled) {
		got.DistributionConfig.Enabled = aws.Bool(false)

		updated, err := client.UpdateDistribution(ctx, &cloudfront.UpdateDistributionInput{
			Id:                 aws.String(id),
			IfMatch:            got.ETag,
			DistributionConfig: got.DistributionConfig,
		})
		if err != nil {
			return fmt.Errorf("disable distribution %s: %w", id, err)
		}

		etag = updated.ETag
	}

	if _, err := client.DeleteDistribution(ctx, &cloudfront.DeleteDistributionInput{Id: aws.String(id), IfMatch: etag}); err != nil {
		return fmt.Errorf("delete distribution %s: %w", id, err)
	}

	return nil
}

// findDistributionByReference returns the ID of the distribution created with
// callerReference.
func findDistributionByReference(ctx context.Context, client *cloudfront.Client, callerReference string) (string, error) {
	pager := cloudfront.NewListDistributionsPaginator(client, &cloudfront.ListDistributionsInput{})

	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return "", fmt.Errorf("list distributions: %w", err)
		}

		if page.DistributionList == nil {
			continue
		}

		for i := range page.DistributionList.Items {
			id := page.DistributionList.Items[i].Id

			got, err := client.GetDistributionConfig(ctx, &cloudfront.GetDistributionConfigInput{Id: id})
			if err != nil {
				return "", fmt.Errorf("get distribution config %s: %w", aws.ToString(id), err)
			}

			if aws.ToString(got.DistributionConfig.CallerReference) == callerReference {
				return aws.ToString(id), nil
			}
		}
	}

	return "", fmt.Errorf("no distribution with caller reference %s", callerReference)
}

func TestRaceSignature(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{
			"closed connection",
			errors.New("exit status 1\n\nError: reading CloudFront Distribution: operation error CloudFront: GetDistribution, https response error StatusCode: 200, RequestID: x, deserialization failed, failed to decode response body, read tcp 127.0.0.1:1->127.0.0.1:2: use of closed network connection"),
			true,
		},
		{
			"replayed create",
			errors.New("exit status 1\n\nError: creating CloudFront Distribution: operation error CloudFront: CreateDistributionWithTags, https response error StatusCode: 409, RequestID: x, DistributionAlreadyExists: A distribution with caller reference terraform-20261124054924470500000001 already exists"),
			true,
		},
		{
			"replayed update",
			errors.New("exit status 1\n\nError: updating CloudFront Distribution (E1): operation error CloudFront: UpdateDistribution, https response error StatusCode: 412, RequestID: x, InvalidIfMatchVersion: The If-Match version is missing or not valid for the resource"),
			true,
		},
		{
			"caller reference from another client",
			errors.New("operation error CloudFront: CreateDistributionWithTags, https response error StatusCode: 409, DistributionAlreadyExists: A distribution with caller reference my-ref already exists"),
			false,
		},
		{
			"unrelated failure",
			errors.New("exit status 1\n\nError: OriginAccessControlInUse"),
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := raceSignature(tt.err) != ""; got != tt.want {
				t.Fatalf("raceSignature = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReplayedReference(t *testing.T) {
	t.Parallel()

	msg := "DistributionAlreadyExists: A distribution with caller reference terraform-20261201080647681300000001 already exists"

	m := replayedReference.FindStringSubmatch(msg)
	if len(m) != 2 || m[1] != "terraform-20261201080647681300000001" {
		t.Fatalf("replayedReference = %v", m)
	}
}
