//go:build integration

package integration

import (
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

// pageThrough lists with pages of one until the last and returns the names
// with prefix.
func pageThrough(t *testing.T, prefix string, page func(token *string) (names []string, next *string, err error)) []string {
	t.Helper()

	var (
		matching []string
		token    *string
	)

	for {
		names, next, err := page(token)
		if err != nil {
			t.Fatal(err)
		}

		if len(names) > 1 {
			t.Fatalf("a page of one holds %d names", len(names))
		}

		for _, name := range names {
			if strings.HasPrefix(name, prefix) {
				matching = append(matching, name)
			}
		}

		if token = next; token == nil {
			return matching
		}
	}
}

// The lists of SES v2 are in name order and complete over their pages.
func TestSESv2_ListPagination(t *testing.T) {
	client := newSESv2Client(t)
	ctx := t.Context()

	const prefix = "sesv2-page-"

	want := []string{prefix + "a", prefix + "b", prefix + "c"}

	for _, name := range []string{want[2], want[0], want[1]} {
		createSESv2Identity(t, client, name+".example.com")
		createSESv2ConfigurationSet(t, client, &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(name)})
		createSESv2Template(t, client, name, &types.EmailTemplateContent{Subject: aws.String("s")})
	}

	lists := map[string]func(token *string) ([]string, *string, error){
		"ListEmailIdentities": func(token *string) ([]string, *string, error) {
			out, err := client.ListEmailIdentities(ctx, &sesv2.ListEmailIdentitiesInput{PageSize: aws.Int32(1), NextToken: token})
			if err != nil {
				return nil, nil, err
			}

			var names []string
			for _, identity := range out.EmailIdentities {
				names = append(names, strings.TrimSuffix(aws.ToString(identity.IdentityName), ".example.com"))
			}

			return names, out.NextToken, nil
		},
		"ListConfigurationSets": func(token *string) ([]string, *string, error) {
			out, err := client.ListConfigurationSets(ctx, &sesv2.ListConfigurationSetsInput{PageSize: aws.Int32(1), NextToken: token})
			if err != nil {
				return nil, nil, err
			}

			return out.ConfigurationSets, out.NextToken, nil
		},
		"ListEmailTemplates": func(token *string) ([]string, *string, error) {
			out, err := client.ListEmailTemplates(ctx, &sesv2.ListEmailTemplatesInput{PageSize: aws.Int32(1), NextToken: token})
			if err != nil {
				return nil, nil, err
			}

			var names []string
			for _, template := range out.TemplatesMetadata {
				names = append(names, aws.ToString(template.TemplateName))
			}

			return names, out.NextToken, nil
		},
	}

	for operation, page := range lists {
		if got := pageThrough(t, prefix, page); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", operation, got, want)
		}
	}

	_, err := client.ListEmailTemplates(ctx, &sesv2.ListEmailTemplatesInput{NextToken: aws.String("not a token")})
	assertAPIErrorCode(t, err, "BadRequestException")
}
