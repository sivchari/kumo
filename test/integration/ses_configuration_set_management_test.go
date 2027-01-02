//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	"github.com/aws/aws-sdk-go-v2/service/ses/types"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/sivchari/golden"
)

// createSESConfigurationSet creates a set through SES v1 and deletes it when
// the test ends.
func createSESConfigurationSet(t *testing.T, client *ses.Client, name string) {
	t.Helper()

	if _, err := client.CreateConfigurationSet(t.Context(), &ses.CreateConfigurationSetInput{
		ConfigurationSet: &types.ConfigurationSet{Name: aws.String(name)},
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteConfigurationSet(context.Background(), &ses.DeleteConfigurationSetInput{
			ConfigurationSetName: aws.String(name),
		})
	})
}

// describeSESConfigurationSet returns everything SES v1 tells about a set.
func describeSESConfigurationSet(t *testing.T, client *ses.Client, name string) *ses.DescribeConfigurationSetOutput {
	t.Helper()

	out, err := client.DescribeConfigurationSet(t.Context(), &ses.DescribeConfigurationSetInput{
		ConfigurationSetName: aws.String(name),
		ConfigurationSetAttributeNames: []types.ConfigurationSetAttribute{
			types.ConfigurationSetAttributeDeliveryOptions,
			types.ConfigurationSetAttributeReputationOptions,
			types.ConfigurationSetAttributeTrackingOptions,
			types.ConfigurationSetAttributeEventDestinations,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// A set made through SES v1 is the one SES v2 has, and v1 can send through it.
func TestSES_ConfigurationSet(t *testing.T) {
	v1 := newSESClient(t)
	v2 := newSESv2Client(t)
	ctx := t.Context()

	const name = "ses-v1-managed"

	createSESConfigurationSet(t, v1, name)

	_, err := v1.CreateConfigurationSet(ctx, &ses.CreateConfigurationSetInput{
		ConfigurationSet: &types.ConfigurationSet{Name: aws.String(name)},
	})
	assertAPIErrorCode(t, err, "ConfigurationSetAlreadyExists")

	if _, err := v2.GetConfigurationSet(ctx, &sesv2.GetConfigurationSetInput{ConfigurationSetName: aws.String(name)}); err != nil {
		t.Fatalf("SES v2 does not have the set: %v", err)
	}

	send := func() error {
		_, err := v1.SendEmail(ctx, &ses.SendEmailInput{
			Source:               aws.String("sets@management.ses.example.com"),
			Destination:          &types.Destination{ToAddresses: []string{"to@example.com"}},
			Message:              &types.Message{Subject: &types.Content{Data: aws.String("s")}, Body: &types.Body{}},
			ConfigurationSetName: aws.String(name),
		})

		return err
	}
	if err := send(); err != nil {
		t.Fatalf("SES v1 cannot send through its own set: %v", err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_new", describeSESConfigurationSet(t, v1, name))

	if _, err := v1.UpdateConfigurationSetSendingEnabled(ctx, &ses.UpdateConfigurationSetSendingEnabledInput{
		ConfigurationSetName: aws.String(name),
		Enabled:              false,
	}); err != nil {
		t.Fatal(err)
	}

	assertAPIErrorCode(t, send(), "ConfigurationSetSendingPausedException")

	if _, err := v1.DeleteConfigurationSet(ctx, &ses.DeleteConfigurationSetInput{ConfigurationSetName: aws.String(name)}); err != nil {
		t.Fatal(err)
	}

	_, err = v1.DescribeConfigurationSet(ctx, &ses.DescribeConfigurationSetInput{ConfigurationSetName: aws.String(name)})
	assertAPIErrorCode(t, err, "ConfigurationSetDoesNotExist")
}

// The options of a set are kept and described.
func TestSES_ConfigurationSetOptions(t *testing.T) {
	client := newSESClient(t)
	ctx := t.Context()

	const name = "ses-v1-options"

	createSESConfigurationSet(t, client, name)

	set := aws.String(name)

	if _, err := client.PutConfigurationSetDeliveryOptions(ctx, &ses.PutConfigurationSetDeliveryOptionsInput{
		ConfigurationSetName: set,
		DeliveryOptions:      &types.DeliveryOptions{TlsPolicy: types.TlsPolicyRequire},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.UpdateConfigurationSetReputationMetricsEnabled(ctx, &ses.UpdateConfigurationSetReputationMetricsEnabledInput{
		ConfigurationSetName: set,
		Enabled:              true,
	}); err != nil {
		t.Fatal(err)
	}

	tracking := &types.TrackingOptions{CustomRedirectDomain: aws.String("links.example.com")}
	if _, err := client.CreateConfigurationSetTrackingOptions(ctx, &ses.CreateConfigurationSetTrackingOptionsInput{
		ConfigurationSetName: set,
		TrackingOptions:      tracking,
	}); err != nil {
		t.Fatal(err)
	}

	_, err := client.CreateConfigurationSetTrackingOptions(ctx, &ses.CreateConfigurationSetTrackingOptionsInput{
		ConfigurationSetName: set,
		TrackingOptions:      tracking,
	})
	assertAPIErrorCode(t, err, "TrackingOptionsAlreadyExistsException")

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_set", describeSESConfigurationSet(t, client, name))

	if _, err := client.DeleteConfigurationSetTrackingOptions(ctx, &ses.DeleteConfigurationSetTrackingOptionsInput{
		ConfigurationSetName: set,
	}); err != nil {
		t.Fatal(err)
	}

	if got := describeSESConfigurationSet(t, client, name).TrackingOptions; got != nil {
		t.Errorf("TrackingOptions = %+v after they were deleted", got)
	}
}

// The sets are listed in order, a page at a time.
func TestSES_ListConfigurationSets(t *testing.T) {
	client := newSESClient(t)

	const prefix = "ses-v1-page-"

	for _, suffix := range []string{"c", "a", "b"} {
		createSESConfigurationSet(t, client, prefix+suffix)
	}

	var (
		names []string
		token *string
	)

	for {
		out, err := client.ListConfigurationSets(t.Context(), &ses.ListConfigurationSetsInput{MaxItems: aws.Int32(1), NextToken: token})
		if err != nil {
			t.Fatal(err)
		}

		if len(out.ConfigurationSets) > 1 {
			t.Fatalf("a page of one holds %d sets", len(out.ConfigurationSets))
		}

		for _, set := range out.ConfigurationSets {
			if name := aws.ToString(set.Name); len(name) > len(prefix) && name[:len(prefix)] == prefix {
				names = append(names, name)
			}
		}

		if token = out.NextToken; token == nil {
			break
		}
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), names)
}
