package cli

import (
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	sesv2Types "github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/spf13/cobra"
)

const (
	flagConfigurationSetName = "configuration-set-name"
	usageConfigurationSet    = "Configuration set name"
)

func newSESv2CreateConfigurationSetCmd() *cobra.Command {
	var name, sending, delivery string

	cmd := &cobra.Command{
		Use:   "create-configuration-set",
		Short: "Create a configuration set",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			input := &sesv2.CreateConfigurationSetInput{ConfigurationSetName: aws.String(name)}

			if sending != "" {
				input.SendingOptions = &sesv2Types.SendingOptions{}
			}

			if delivery != "" {
				input.DeliveryOptions = &sesv2Types.DeliveryOptions{}
			}

			if err := errors.Join(
				parseJSONFlag("sending-options", sending, input.SendingOptions),
				parseJSONFlag("delivery-options", delivery, input.DeliveryOptions),
			); err != nil {
				return err
			}

			out, err := newSESv2Client(&cfg).CreateConfigurationSet(cmd.Context(), input)
			if err != nil {
				return fmt.Errorf("create-configuration-set failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&name, flagConfigurationSetName, "", usageConfigurationSet)
	cmd.Flags().StringVar(&sending, "sending-options", "", "Sending options (JSON)")
	cmd.Flags().StringVar(&delivery, "delivery-options", "", "Delivery options (JSON)")

	return cmd
}

func newSESv2GetConfigurationSetCmd() *cobra.Command {
	var name string

	cmd := &cobra.Command{
		Use:   "get-configuration-set",
		Short: "Get a configuration set",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			out, err := newSESv2Client(&cfg).GetConfigurationSet(cmd.Context(), &sesv2.GetConfigurationSetInput{
				ConfigurationSetName: aws.String(name),
			})
			if err != nil {
				return fmt.Errorf("get-configuration-set failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&name, flagConfigurationSetName, "", usageConfigurationSet)

	return cmd
}

func newSESv2ListConfigurationSetsCmd() *cobra.Command {
	var nextToken string

	var pageSize int32

	cmd := &cobra.Command{
		Use:   "list-configuration-sets",
		Short: "List configuration sets",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			input := &sesv2.ListConfigurationSetsInput{NextToken: optionalString(nextToken)}
			if pageSize > 0 {
				input.PageSize = aws.Int32(pageSize)
			}

			out, err := newSESv2Client(&cfg).ListConfigurationSets(cmd.Context(), input)
			if err != nil {
				return fmt.Errorf("list-configuration-sets failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&nextToken, "next-token", "", "Pagination token")
	cmd.Flags().Int32Var(&pageSize, "page-size", 0, "Maximum number of results")

	return cmd
}

func newSESv2DeleteConfigurationSetCmd() *cobra.Command {
	var name string

	cmd := &cobra.Command{
		Use:   "delete-configuration-set",
		Short: "Delete a configuration set",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			_, err = newSESv2Client(&cfg).DeleteConfigurationSet(cmd.Context(), &sesv2.DeleteConfigurationSetInput{
				ConfigurationSetName: aws.String(name),
			})
			if err != nil {
				return fmt.Errorf("delete-configuration-set failed: %w", err)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&name, flagConfigurationSetName, "", usageConfigurationSet)

	return cmd
}

func newSESv2DeleteEmailIdentityCmd() *cobra.Command {
	var emailIdentity string

	cmd := &cobra.Command{
		Use:   "delete-email-identity",
		Short: "Delete an email identity",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			_, err = newSESv2Client(&cfg).DeleteEmailIdentity(cmd.Context(), &sesv2.DeleteEmailIdentityInput{
				EmailIdentity: aws.String(emailIdentity),
			})
			if err != nil {
				return fmt.Errorf("delete-email-identity failed: %w", err)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&emailIdentity, "email-identity", "", "Email address or domain")

	return cmd
}

func newSESv2UpdateEmailTemplateCmd() *cobra.Command {
	var name, content string

	cmd := &cobra.Command{
		Use:   "update-email-template",
		Short: "Update an email template",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			input := &sesv2.UpdateEmailTemplateInput{TemplateName: aws.String(name), TemplateContent: &sesv2Types.EmailTemplateContent{}}
			if err := parseJSONFlag("template-content", content, input.TemplateContent); err != nil {
				return err
			}

			if _, err := newSESv2Client(&cfg).UpdateEmailTemplate(cmd.Context(), input); err != nil {
				return fmt.Errorf("update-email-template failed: %w", err)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&name, "template-name", "", "Template name")
	cmd.Flags().StringVar(&content, "template-content", "", "Template content (JSON)")

	return cmd
}

func newSESv2SendBulkEmailCmd() *cobra.Command {
	var from, defaultContent, entries, configurationSet string

	cmd := &cobra.Command{
		Use:   "send-bulk-email",
		Short: "Send a templated email to several destinations",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			input := &sesv2.SendBulkEmailInput{
				FromEmailAddress:     aws.String(from),
				DefaultContent:       &sesv2Types.BulkEmailContent{},
				ConfigurationSetName: optionalString(configurationSet),
			}
			if err := errors.Join(
				parseJSONFlag("default-content", defaultContent, input.DefaultContent),
				parseJSONFlag("bulk-email-entries", entries, &input.BulkEmailEntries),
			); err != nil {
				return err
			}

			out, err := newSESv2Client(&cfg).SendBulkEmail(cmd.Context(), input)
			if err != nil {
				return fmt.Errorf("send-bulk-email failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&from, "from-email-address", "", "Sender email address")
	cmd.Flags().StringVar(&defaultContent, "default-content", "", "Default content (JSON)")
	cmd.Flags().StringVar(&entries, "bulk-email-entries", "", "Destinations and replacements (JSON)")
	cmd.Flags().StringVar(&configurationSet, flagConfigurationSetName, "", usageConfigurationSet)

	return cmd
}
