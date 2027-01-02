//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/sivchari/golden"
)

// deleteSESv2Identity removes an identity that a test made.
func deleteSESv2Identity(client *sesv2.Client, name string) {
	_, _ = client.DeleteEmailIdentity(context.Background(), &sesv2.DeleteEmailIdentityInput{EmailIdentity: aws.String(name)})
}

// getSESv2Identity returns the identity name.
func getSESv2Identity(t *testing.T, client *sesv2.Client, name string) *sesv2.GetEmailIdentityOutput {
	t.Helper()

	out, err := client.GetEmailIdentity(t.Context(), &sesv2.GetEmailIdentityInput{EmailIdentity: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

// What an identity is created with is returned, with the three tokens of Easy
// DKIM.
func TestSESv2_CreateEmailIdentitySettings(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const (
		domain = "settings.identity.sesv2.example.com"
		set    = "sesv2-identity-default"
	)

	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(set)})

	created, err := client.CreateEmailIdentity(ctx, &sesv2.CreateEmailIdentityInput{
		EmailIdentity:        aws.String(domain),
		ConfigurationSetName: aws.String(set),
		Tags:                 []types.Tag{{Key: aws.String("team"), Value: aws.String("mail")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { deleteSESv2Identity(client, domain) })

	identity := getSESv2Identity(t, client, domain)

	if got := len(identity.DkimAttributes.Tokens); got != 3 || len(created.DkimAttributes.Tokens) != 3 {
		t.Errorf("DKIM tokens = %d, want 3", got)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata", "Tokens")).Assert(t.Name(), identity)

	_, err = client.CreateEmailIdentity(ctx, &sesv2.CreateEmailIdentityInput{
		EmailIdentity:        aws.String("no-set." + domain),
		ConfigurationSetName: aws.String("sesv2-identity-no-such-set"),
	})
	assertAPIErrorCode(t, err, "NotFoundException")
}

// A domain can bring its own DKIM key.
func TestSESv2_CreateEmailIdentityOwnDkimKey(t *testing.T) {
	client := newSESv2Client(t)

	const domain = "own-key.identity.sesv2.example.com"

	if _, err := client.CreateEmailIdentity(t.Context(), &sesv2.CreateEmailIdentityInput{
		EmailIdentity: aws.String(domain),
		DkimSigningAttributes: &types.DkimSigningAttributes{
			DomainSigningPrivateKey: aws.String("not-a-real-key"),
			DomainSigningSelector:   aws.String("selector1"),
		},
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { deleteSESv2Identity(client, domain) })

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), getSESv2Identity(t, client, domain))
}

// The settings of an identity can be changed one group at a time.
func TestSESv2_PutEmailIdentityAttributes(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const (
		domain = "put.identity.sesv2.example.com"
		set    = "sesv2-identity-put"
	)

	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(set)})
	createSESv2Identity(t, client, domain)

	identity := aws.String(domain)

	if _, err := client.PutEmailIdentityMailFromAttributes(ctx, &sesv2.PutEmailIdentityMailFromAttributesInput{
		EmailIdentity:       identity,
		MailFromDomain:      aws.String("bounce." + domain),
		BehaviorOnMxFailure: types.BehaviorOnMxFailureRejectMessage,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.PutEmailIdentityFeedbackAttributes(ctx, &sesv2.PutEmailIdentityFeedbackAttributesInput{
		EmailIdentity: identity, EmailForwardingEnabled: false,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.PutEmailIdentityDkimAttributes(ctx, &sesv2.PutEmailIdentityDkimAttributesInput{
		EmailIdentity: identity, SigningEnabled: false,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.PutEmailIdentityConfigurationSetAttributes(ctx, &sesv2.PutEmailIdentityConfigurationSetAttributesInput{
		EmailIdentity: identity, ConfigurationSetName: aws.String(set),
	}); err != nil {
		t.Fatal(err)
	}

	signing, err := client.PutEmailIdentityDkimSigningAttributes(ctx, &sesv2.PutEmailIdentityDkimSigningAttributesInput{
		EmailIdentity:           identity,
		SigningAttributesOrigin: types.DkimSigningAttributesOriginExternal,
		SigningAttributes: &types.DkimSigningAttributes{
			DomainSigningPrivateKey: aws.String("not-a-real-key"),
			DomainSigningSelector:   aws.String("selector2"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name()+"_signing", signing)
	golden.New(t, golden.WithIgnoreFields("ResultMetadata")).Assert(t.Name(), getSESv2Identity(t, client, domain))

	_, err = client.PutEmailIdentityFeedbackAttributes(ctx, &sesv2.PutEmailIdentityFeedbackAttributesInput{
		EmailIdentity: aws.String("missing." + domain),
	})
	assertAPIErrorCode(t, err, "NotFoundException")
}

// A message from an identity with a default configuration set goes through that
// set, unless the request names another.
func TestSESv2_IdentityDefaultConfigurationSet(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const (
		domain = "default.identity.sesv2.example.com"
		paused = "sesv2-identity-paused"
		other  = "sesv2-identity-other"
	)

	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{
		ConfigurationSetName: aws.String(paused),
		SendingOptions:       &types.SendingOptions{SendingEnabled: false},
	})
	createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(other)})

	if _, err := client.CreateEmailIdentity(ctx, &sesv2.CreateEmailIdentityInput{
		EmailIdentity:        aws.String(domain),
		ConfigurationSetName: aws.String(paused),
	}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { deleteSESv2Identity(client, domain) })

	send := func(set *string) (*sesv2.SendEmailOutput, error) {
		return client.SendEmail(ctx, &sesv2.SendEmailInput{
			FromEmailAddress:     aws.String("Sender <sender@" + domain + ">"),
			ConfigurationSetName: set,
			Destination:          &types.Destination{ToAddresses: []string{"to@example.com"}},
			Content:              &types.EmailContent{Simple: &types.Message{Subject: &types.Content{Data: aws.String("s")}, Body: &types.Body{}}},
		})
	}

	_, err := send(nil)
	assertAPIErrorCode(t, err, "SendingPausedException")

	since := time.Now()

	out, err := send(aws.String(other))
	if err != nil {
		t.Fatal(err)
	}

	if got := sesv2SentEmail(t, out.MessageId, since)["ConfigurationSetName"]; got != other {
		t.Errorf("configuration set = %v, want %q", got, other)
	}
}
