//go:build integration

package integration

import (
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ses"
	"github.com/aws/aws-sdk-go-v2/service/ses/types"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	sesv2types "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

// rawMessageNaming returns a raw message that names a configuration set in its
// header.
func rawMessageNaming(set string) []byte {
	return []byte("From: header@configuration.ses.example.com\r\nTo: to@example.com\r\n" +
		"X-SES-CONFIGURATION-SET: " + set + "\r\nSubject: s\r\n\r\nb")
}

// A raw message names its configuration set in a header, which is checked and
// recorded like that of a request. The request wins over the header.
func TestSES_ConfigurationSetHeader(t *testing.T) {
	v1 := newSESClient(t)
	v2 := newSESv2Client(t)
	ctx := t.Context()

	const (
		named   = "ses-header-set"
		other   = "ses-header-request-set"
		missing = "ses-header-no-such-set"
	)

	for _, name := range []string{named, other} {
		createSESv2ConfigurationSet(t, v2, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(name)})
	}

	sendV1 := func(header string, request *string) (string, error) {
		out, err := v1.SendRawEmail(ctx, &ses.SendRawEmailInput{
			RawMessage:           &types.RawMessage{Data: rawMessageNaming(header)},
			ConfigurationSetName: request,
		})
		if err != nil {
			return "", err
		}

		return aws.ToString(out.MessageId), nil
	}
	sendV2 := func(header string, request *string) (string, error) {
		out, err := v2.SendEmail(ctx, &sesv2.SendEmailInput{
			Content:              &sesv2types.EmailContent{Raw: &sesv2types.RawMessage{Data: rawMessageNaming(header)}},
			ConfigurationSetName: request,
		})
		if err != nil {
			return "", err
		}

		return aws.ToString(out.MessageId), nil
	}

	_, err := sendV1(missing, nil)
	assertAPIErrorCode(t, err, "ConfigurationSetDoesNotExist")

	_, err = sendV2(missing, nil)
	assertAPIErrorCode(t, err, "NotFoundException")

	since := time.Now()

	for api, send := range map[string]func(string, *string) (string, error){"v1": sendV1, "v2": sendV2} {
		for _, tt := range []struct {
			header  string
			request *string
			want    string
		}{
			{header: named, want: named},
			{header: missing, request: aws.String(other), want: other},
		} {
			id, err := send(tt.header, tt.request)
			if err != nil {
				t.Fatalf("%s: send with header %q: %v", api, tt.header, err)
			}

			if got := sesv2SentEmail(t, aws.String(id), since)["ConfigurationSetName"]; got != tt.want {
				t.Errorf("%s: recorded configuration set = %v, want %q", api, got, tt.want)
			}
		}
	}
}
