package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3Types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/spf13/cobra"
)

func newS3APICmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "s3api",
		Short: "S3 API commands",
	}

	cmd.AddCommand(
		newS3APIPutObjectCmd(),
		newS3APIPutBucketNotificationConfigurationCmd(),
		newS3APIPutBucketCorsCmd(),
	)

	return cmd
}

func newS3APIPutObjectCmd() *cobra.Command {
	var bucket, key string

	cmd := &cobra.Command{
		Use:   "put-object",
		Short: "Put an object into S3",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			client := s3.NewFromConfig(cfg, func(o *s3.Options) {
				o.BaseEndpoint = aws.String(endpointURL)
				o.UsePathStyle = true
			})

			_, err = client.PutObject(cmd.Context(), &s3.PutObjectInput{
				Bucket: aws.String(bucket),
				Key:    aws.String(key),
				Body:   strings.NewReader(""),
			})
			if err != nil {
				return fmt.Errorf("put-object failed: %w", err)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&bucket, "bucket", "", "Bucket name")
	cmd.Flags().StringVar(&key, "key", "", "Object key")
	cmd.Flags().Int64("content-length", 0, "Content length (ignored)")

	return cmd
}

func newS3APIPutBucketNotificationConfigurationCmd() *cobra.Command {
	var bucket, notifConfig string

	cmd := &cobra.Command{
		Use:   "put-bucket-notification-configuration",
		Short: "Set bucket notification configuration",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			client := s3.NewFromConfig(cfg, func(o *s3.Options) {
				o.BaseEndpoint = aws.String(endpointURL)
				o.UsePathStyle = true
			})

			input := &s3.PutBucketNotificationConfigurationInput{
				Bucket:                    aws.String(bucket),
				NotificationConfiguration: &s3Types.NotificationConfiguration{},
			}

			if err := decodeJSONFlag(notifConfig, input.NotificationConfiguration); err != nil {
				return fmt.Errorf("put-bucket-notification-configuration: parse --notification-configuration: %w", err)
			}

			_, err = client.PutBucketNotificationConfiguration(cmd.Context(), input)
			if err != nil {
				return fmt.Errorf("put-bucket-notification-configuration failed: %w", err)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&bucket, "bucket", "", "Bucket name")
	cmd.Flags().StringVar(&notifConfig, "notification-configuration", "", "Notification configuration (JSON)")

	return cmd
}

func newS3APIPutBucketCorsCmd() *cobra.Command {
	var bucket, corsConfig string

	cmd := &cobra.Command{
		Use:   "put-bucket-cors",
		Short: "Set bucket CORS configuration",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			client := s3.NewFromConfig(cfg, func(o *s3.Options) {
				o.BaseEndpoint = aws.String(endpointURL)
				o.UsePathStyle = true
			})

			input := &s3.PutBucketCorsInput{
				Bucket:            aws.String(bucket),
				CORSConfiguration: &s3Types.CORSConfiguration{},
			}

			if err := decodeJSONFlag(corsConfig, input.CORSConfiguration); err != nil {
				return fmt.Errorf("put-bucket-cors: parse --cors-configuration: %w", err)
			}

			_, err = client.PutBucketCors(cmd.Context(), input)
			if err != nil {
				return fmt.Errorf("put-bucket-cors failed: %w", err)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&bucket, "bucket", "", "Bucket name")
	cmd.Flags().StringVar(&corsConfig, "cors-configuration", "", "CORS configuration (JSON)")

	return cmd
}

// decodeJSONFlag decodes the JSON value of a flag into v. Like the AWS CLI, it
// refuses fields v does not have, which would otherwise be dropped.
func decodeJSONFlag(value string, v any) error {
	decoder := json.NewDecoder(strings.NewReader(value))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("a JSON value is required")
		}

		return fmt.Errorf("invalid JSON: %w", err)
	}

	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("unexpected data after the JSON value")
	}

	return nil
}
