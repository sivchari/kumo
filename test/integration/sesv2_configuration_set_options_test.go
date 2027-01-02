//go:build integration

package integration

import (
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/sivchari/golden"
)

// getSESv2ConfigurationSet returns the set name.
func getSESv2ConfigurationSet(t *testing.T, client *sesv2.Client, name string) *sesv2.GetConfigurationSetOutput {
	t.Helper()

	out, err := client.GetConfigurationSet(t.Context(), &sesv2.GetConfigurationSetInput{ConfigurationSetName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// Every option a set is created with is returned.
func TestSESv2_CreateConfigurationSetOptions(t *testing.T) {
	client := newSESv2Client(t)

	const name = "sesv2-all-options"

	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{
		ConfigurationSetName: aws.String(name),
		ArchivingOptions:     &types.ArchivingOptions{ArchiveArn: aws.String("arn:aws:ses:us-east-1:000000000000:mailmanager-archive/a")},
		DeliveryOptions: &types.DeliveryOptions{
			TlsPolicy:          types.TlsPolicyRequire,
			SendingPoolName:    aws.String("pool"),
			MaxDeliverySeconds: aws.Int64(600),
		},
		ReputationOptions: &types.ReputationOptions{
			ReputationMetricsEnabled: true,
			LastFreshStart:           aws.Time(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
		},
		SendingOptions:     &types.SendingOptions{SendingEnabled: true},
		SuppressionOptions: &types.SuppressionOptions{SuppressedReasons: []types.SuppressionListReason{types.SuppressionListReasonBounce}},
		TrackingOptions: &types.TrackingOptions{
			CustomRedirectDomain: aws.String("links.example.com"),
			HttpsPolicy:          types.HttpsPolicyRequire,
		},
		VdmOptions: &types.VdmOptions{DashboardOptions: &types.DashboardOptions{EngagementMetrics: types.FeatureStatusEnabled}},
	})

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), getSESv2ConfigurationSet(t, client, name))
}

// Each group of options can be replaced on its own.
func TestSESv2_PutConfigurationSetOptions(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const name = "sesv2-put-options"

	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(name)})

	set := aws.String(name)

	for operation, put := range map[string]func() error{
		"PutConfigurationSetSendingOptions": func() error {
			_, err := client.PutConfigurationSetSendingOptions(ctx, &sesv2.PutConfigurationSetSendingOptionsInput{
				ConfigurationSetName: set, SendingEnabled: false,
			})

			return err
		},
		"PutConfigurationSetDeliveryOptions": func() error {
			_, err := client.PutConfigurationSetDeliveryOptions(ctx, &sesv2.PutConfigurationSetDeliveryOptionsInput{
				ConfigurationSetName: set, TlsPolicy: types.TlsPolicyOptional, SendingPoolName: aws.String("other"),
			})

			return err
		},
		"PutConfigurationSetReputationOptions": func() error {
			_, err := client.PutConfigurationSetReputationOptions(ctx, &sesv2.PutConfigurationSetReputationOptionsInput{
				ConfigurationSetName: set, ReputationMetricsEnabled: true,
			})

			return err
		},
		"PutConfigurationSetSuppressionOptions": func() error {
			_, err := client.PutConfigurationSetSuppressionOptions(ctx, &sesv2.PutConfigurationSetSuppressionOptionsInput{
				ConfigurationSetName: set, SuppressedReasons: []types.SuppressionListReason{types.SuppressionListReasonComplaint},
			})

			return err
		},
		"PutConfigurationSetTrackingOptions": func() error {
			_, err := client.PutConfigurationSetTrackingOptions(ctx, &sesv2.PutConfigurationSetTrackingOptionsInput{
				ConfigurationSetName: set, CustomRedirectDomain: aws.String("click.example.com"),
			})

			return err
		},
		"PutConfigurationSetVdmOptions": func() error {
			_, err := client.PutConfigurationSetVdmOptions(ctx, &sesv2.PutConfigurationSetVdmOptionsInput{
				ConfigurationSetName: set,
				VdmOptions:           &types.VdmOptions{GuardianOptions: &types.GuardianOptions{OptimizedSharedDelivery: types.FeatureStatusEnabled}},
			})

			return err
		},
		"PutConfigurationSetArchivingOptions": func() error {
			_, err := client.PutConfigurationSetArchivingOptions(ctx, &sesv2.PutConfigurationSetArchivingOptionsInput{
				ConfigurationSetName: set, ArchiveArn: aws.String("arn:aws:ses:us-east-1:000000000000:mailmanager-archive/b"),
			})

			return err
		},
	} {
		if err := put(); err != nil {
			t.Errorf("%s: %v", operation, err)
		}
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), getSESv2ConfigurationSet(t, client, name))

	_, err := client.PutConfigurationSetSendingOptions(ctx, &sesv2.PutConfigurationSetSendingOptionsInput{
		ConfigurationSetName: aws.String("sesv2-no-such-set"),
	})
	assertAPIErrorCode(t, err, "NotFoundException")
}

// A name in use is refused with status 400, as by AWS.
func TestSESv2_AlreadyExistsStatus(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const name = "sesv2-taken"

	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(name)})
	createSESv2Identity(t, client, "taken@status.sesv2.example.com")
	createSESv2Template(t, client, name, &types.EmailTemplateContent{Subject: aws.String("s")})

	_, err := client.CreateConfigurationSet(ctx, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(name)})
	assertAPIErrorCode(t, err, "AlreadyExistsException")
	assertHTTPStatus(t, err, 400)

	_, err = client.CreateEmailIdentity(ctx, &sesv2.CreateEmailIdentityInput{EmailIdentity: aws.String("taken@status.sesv2.example.com")})
	assertAPIErrorCode(t, err, "AlreadyExistsException")
	assertHTTPStatus(t, err, 400)

	_, err = client.CreateEmailTemplate(ctx, &sesv2.CreateEmailTemplateInput{
		TemplateName:    aws.String(name),
		TemplateContent: &types.EmailTemplateContent{Subject: aws.String("s")},
	})
	assertAPIErrorCode(t, err, "AlreadyExistsException")
	assertHTTPStatus(t, err, 400)
}
