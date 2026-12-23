package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/spf13/cobra"
)

const (
	s3Scheme = "s3://"
	// stdinSource is the source argument that uploads standard input.
	stdinSource = "-"
)

func newS3CpCmd() *cobra.Command {
	var contentType string

	cmd := &cobra.Command{
		Use:   "cp <file|-> s3://bucket[/key]",
		Short: "Upload a file or standard input to S3",
		Long: `Upload a file, or standard input when the source is "-", to S3.

When the destination has no key, or its key ends in "/", the file name is
appended. Downloads and copies between buckets are not supported.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			source := args[0]

			bucket, key, err := parseCpTarget(source, args[1])
			if err != nil {
				return err
			}

			body, closeBody, err := openCpSource(source, cmd.InOrStdin())
			if err != nil {
				return err
			}
			defer closeBody()

			if contentType == "" {
				contentType = guessContentType(source)
			}

			if err := uploadObject(cmd.Context(), bucket, key, contentType, body); err != nil {
				return fmt.Errorf("upload failed: %s to %s%s/%s: %w", source, s3Scheme, bucket, key, err)
			}

			// Like the AWS CLI, print nothing for standard input.
			if source == stdinSource {
				return nil
			}

			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "upload: %s to %s%s/%s\n", source, s3Scheme, bucket, key); err != nil {
				return fmt.Errorf("failed to write output: %w", err)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&contentType, "content-type", "", "Content type (default: guessed from the file extension)")

	return cmd
}

// uploadObject stores body as key in bucket. An empty contentType leaves the
// choice to the server.
func uploadObject(ctx context.Context, bucket, key, contentType string, body io.Reader) error {
	cfg, err := newAWSConfig(ctx)
	if err != nil {
		return err
	}

	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpointURL)
		o.UsePathStyle = true
	})

	input := &s3.PutObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
		Body:   body,
	}
	if contentType != "" {
		input.ContentType = aws.String(contentType)
	}

	if _, err := client.PutObject(ctx, input); err != nil {
		return fmt.Errorf("put object: %w", err)
	}

	return nil
}

// parseCpTarget returns the bucket and key that source is uploaded to.
func parseCpTarget(source, destination string) (bucket, key string, err error) {
	if strings.HasPrefix(source, s3Scheme) {
		return "", "", fmt.Errorf("unsupported source %q: only uploads from a file or standard input are supported", source)
	}

	target, ok := strings.CutPrefix(destination, s3Scheme)
	if !ok {
		return "", "", fmt.Errorf("invalid destination %q: want s3://bucket[/key]", destination)
	}

	bucket, key, _ = strings.Cut(target, "/")
	if bucket == "" {
		return "", "", fmt.Errorf("invalid destination %q: missing bucket name", destination)
	}

	if key == "" || strings.HasSuffix(key, "/") {
		if source == stdinSource {
			return "", "", fmt.Errorf("invalid destination %q: a full key is required when reading from standard input", destination)
		}

		key += filepath.Base(source)
	}

	return bucket, key, nil
}

// openCpSource opens source for reading. The returned function closes it.
func openCpSource(source string, stdin io.Reader) (io.ReadSeeker, func(), error) {
	if source == stdinSource {
		// The SDK needs a seekable body to compute the payload hash.
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to read standard input: %w", err)
		}

		return bytes.NewReader(data), func() {}, nil
	}

	info, err := os.Stat(source)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read source: %w", err)
	}

	if info.IsDir() {
		return nil, nil, fmt.Errorf("failed to read source %q: is a directory", source)
	}

	f, err := os.Open(filepath.Clean(source))
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read source: %w", err)
	}

	return f, func() { _ = f.Close() }, nil
}

// guessContentType returns the media type for source's extension, or "" when
// it is unknown. Like the AWS CLI, it leaves out the charset parameter that
// mime.TypeByExtension adds to text types.
func guessContentType(source string) string {
	mediaType, _, err := mime.ParseMediaType(mime.TypeByExtension(filepath.Ext(source)))
	if err != nil {
		return ""
	}

	return mediaType
}
