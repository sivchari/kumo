package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	sesv2Types "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/spf13/cobra"

	"github.com/sivchari/kumo/internal/cligen"
)

func newSESv2Cmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sesv2",
		Short: "SES v2 commands",
	}

	cmd.AddCommand(
		newSESv2SendEmailCmd(),
		newSESv2CreateEmailIdentityCmd(),
		newSESv2GetEmailIdentityCmd(),
		newSESv2ListEmailIdentitiesCmd(),
		newSESv2CreateEmailTemplateCmd(),
		newSESv2GetEmailTemplateCmd(),
		newSESv2ListEmailTemplatesCmd(),
		newSESv2DeleteEmailTemplateCmd(),
		newSESv2UpdateEmailTemplateCmd(),
		newSESv2SendBulkEmailCmd(),
		newSESv2DeleteEmailIdentityCmd(),
		newSESv2CreateConfigurationSetCmd(),
		newSESv2GetConfigurationSetCmd(),
		newSESv2ListConfigurationSetsCmd(),
		newSESv2DeleteConfigurationSetCmd(),
	)

	return cmd
}

// newSESv2Client builds a SES v2 client.
func newSESv2Client(cfg *aws.Config) *sesv2.Client {
	return sesv2.NewFromConfig(*cfg, func(o *sesv2.Options) {
		o.BaseEndpoint = aws.String(endpointURL)
	})
}

// sesv2SendEmailFlags are the flags of send-email.
type sesv2SendEmailFlags struct {
	from, destination, content, configurationSet, emailTags string
	replyTo                                                 []string
}

// input returns the request that the flags make.
func (f *sesv2SendEmailFlags) input() (*sesv2.SendEmailInput, error) {
	input := &sesv2.SendEmailInput{
		FromEmailAddress:     aws.String(f.from),
		Destination:          &sesv2Types.Destination{},
		Content:              &sesv2Types.EmailContent{},
		ConfigurationSetName: optionalString(f.configurationSet),
		ReplyToAddresses:     f.replyTo,
	}

	if err := errors.Join(
		parseJSONFlag("destination", f.destination, input.Destination),
		parseJSONFlag("content", f.content, input.Content),
		parseJSONFlag("email-tags", f.emailTags, &input.EmailTags),
	); err != nil {
		return nil, err
	}

	return input, nil
}

func newSESv2SendEmailCmd() *cobra.Command {
	var flags sesv2SendEmailFlags

	cmd := &cobra.Command{
		Use:   "send-email",
		Short: "Send an email",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			input, err := flags.input()
			if err != nil {
				return err
			}

			out, err := newSESv2Client(&cfg).SendEmail(cmd.Context(), input)
			if err != nil {
				return fmt.Errorf("send-email failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&flags.from, "from-email-address", "", "Sender email address")
	cmd.Flags().StringVar(&flags.destination, "destination", "", "Destination (JSON)")
	cmd.Flags().StringVar(&flags.content, "content", "", "Email content (JSON)")
	cmd.Flags().StringVar(&flags.configurationSet, "configuration-set-name", "", "Configuration set name")
	cmd.Flags().StringSliceVar(&flags.replyTo, "reply-to-addresses", nil, "Reply-To addresses")
	cmd.Flags().StringVar(&flags.emailTags, "email-tags", "", "Message tags (JSON)")

	return cmd
}

// optionalString returns the value of a flag that may be left out.
func optionalString(value string) *string {
	if value == "" {
		return nil
	}

	return aws.String(value)
}

// parseJSONFlag decodes the value of the flag name into target, which keeps
// what it holds if the flag is not given. Binary values in it are read as
// --cli-binary-format says.
func parseJSONFlag(name, value string, target any) error {
	if value == "" {
		return nil
	}

	if err := cligen.UnmarshalJSONWithBlobs([]byte(value), target, decodeBlob); err != nil {
		return fmt.Errorf("failed to parse %s: %w", name, err)
	}

	return nil
}

func newSESv2CreateEmailIdentityCmd() *cobra.Command {
	var emailIdentity string

	cmd := &cobra.Command{
		Use:   "create-email-identity",
		Short: "Create an email identity",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			out, err := newSESv2Client(&cfg).CreateEmailIdentity(cmd.Context(), &sesv2.CreateEmailIdentityInput{
				EmailIdentity: aws.String(emailIdentity),
			})
			if err != nil {
				return fmt.Errorf("create-email-identity failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&emailIdentity, "email-identity", "", "Email address or domain to verify")

	return cmd
}

func newSESv2GetEmailIdentityCmd() *cobra.Command {
	var emailIdentity string

	cmd := &cobra.Command{
		Use:   "get-email-identity",
		Short: "Get an email identity",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			out, err := newSESv2Client(&cfg).GetEmailIdentity(cmd.Context(), &sesv2.GetEmailIdentityInput{
				EmailIdentity: aws.String(emailIdentity),
			})
			if err != nil {
				return fmt.Errorf("get-email-identity failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&emailIdentity, "email-identity", "", "Email address or domain")

	return cmd
}

func newSESv2ListEmailIdentitiesCmd() *cobra.Command {
	var nextToken string

	var pageSize int32

	cmd := &cobra.Command{
		Use:   "list-email-identities",
		Short: "List email identities",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			input := &sesv2.ListEmailIdentitiesInput{}
			if nextToken != "" {
				input.NextToken = aws.String(nextToken)
			}

			if pageSize > 0 {
				input.PageSize = aws.Int32(pageSize)
			}

			out, err := newSESv2Client(&cfg).ListEmailIdentities(cmd.Context(), input)
			if err != nil {
				return fmt.Errorf("list-email-identities failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&nextToken, "next-token", "", "Pagination token")
	cmd.Flags().Int32Var(&pageSize, "page-size", 0, "Maximum number of results")

	return cmd
}

func newSESv2CreateEmailTemplateCmd() *cobra.Command {
	var templateName, templateContentJSON string

	cmd := &cobra.Command{
		Use:   "create-email-template",
		Short: "Create an email template",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			var content sesv2Types.EmailTemplateContent
			if err := json.Unmarshal([]byte(templateContentJSON), &content); err != nil {
				return fmt.Errorf("failed to parse template-content: %w", err)
			}

			out, err := newSESv2Client(&cfg).CreateEmailTemplate(cmd.Context(), &sesv2.CreateEmailTemplateInput{
				TemplateName:    aws.String(templateName),
				TemplateContent: &content,
			})
			if err != nil {
				return fmt.Errorf("create-email-template failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&templateName, "template-name", "", "Template name")
	cmd.Flags().StringVar(&templateContentJSON, "template-content", "", "Template content (JSON)")

	return cmd
}

func newSESv2GetEmailTemplateCmd() *cobra.Command {
	var templateName string

	cmd := &cobra.Command{
		Use:   "get-email-template",
		Short: "Get an email template",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			out, err := newSESv2Client(&cfg).GetEmailTemplate(cmd.Context(), &sesv2.GetEmailTemplateInput{
				TemplateName: aws.String(templateName),
			})
			if err != nil {
				return fmt.Errorf("get-email-template failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&templateName, "template-name", "", "Template name")

	return cmd
}

func newSESv2ListEmailTemplatesCmd() *cobra.Command {
	var nextToken string

	var pageSize int32

	cmd := &cobra.Command{
		Use:   "list-email-templates",
		Short: "List email templates",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			input := &sesv2.ListEmailTemplatesInput{}
			if nextToken != "" {
				input.NextToken = aws.String(nextToken)
			}

			if pageSize > 0 {
				input.PageSize = aws.Int32(pageSize)
			}

			out, err := newSESv2Client(&cfg).ListEmailTemplates(cmd.Context(), input)
			if err != nil {
				return fmt.Errorf("list-email-templates failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&nextToken, "next-token", "", "Pagination token")
	cmd.Flags().Int32Var(&pageSize, "page-size", 0, "Maximum number of results")

	return cmd
}

func newSESv2DeleteEmailTemplateCmd() *cobra.Command {
	var templateName string

	cmd := &cobra.Command{
		Use:   "delete-email-template",
		Short: "Delete an email template",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			_, err = newSESv2Client(&cfg).DeleteEmailTemplate(cmd.Context(), &sesv2.DeleteEmailTemplateInput{
				TemplateName: aws.String(templateName),
			})
			if err != nil {
				return fmt.Errorf("delete-email-template failed: %w", err)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&templateName, "template-name", "", "Template name")

	return cmd
}

// encodeJSON writes v to stdout as JSON, matching the AWS CLI's default
// output format.
func encodeJSON(v any) error {
	if err := json.NewEncoder(os.Stdout).Encode(v); err != nil {
		return fmt.Errorf("failed to encode output: %w", err)
	}

	return nil
}
