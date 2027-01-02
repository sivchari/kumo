package cli

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	"github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/spf13/cobra"

	"github.com/sivchari/kumo/internal/cligen"
)

// KinesisOverrideCommands returns the Kinesis commands cli-gen cannot
// auto-generate (see internal/cligen/overrides.go's skipAutoGeneration).
func KinesisOverrideCommands() []*cobra.Command {
	return []*cobra.Command{
		newKinesisPutRecordsCmd(),
	}
}

func newKinesisPutRecordsCmd() *cobra.Command {
	var records []string

	var streamARN, streamID, streamName string

	cmd := &cobra.Command{
		Use:   "put-records",
		Short: "PutRecords",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			client := kinesis.NewFromConfig(cfg, func(o *kinesis.Options) {
				o.BaseEndpoint = aws.String(endpointURL)
			})

			input := &kinesis.PutRecordsInput{}

			for _, raw := range records {
				entries, err := parseKinesisRecords(raw)
				if err != nil {
					return fmt.Errorf("put-records: parse --records: %w", err)
				}

				input.Records = append(input.Records, entries...)
			}

			if cmd.Flags().Changed("stream-arn") {
				input.StreamARN = aws.String(streamARN)
			}

			if cmd.Flags().Changed("stream-id") {
				input.StreamId = aws.String(streamID)
			}

			if cmd.Flags().Changed("stream-name") {
				input.StreamName = aws.String(streamName)
			}

			out, err := client.PutRecords(cmd.Context(), input)
			if err != nil {
				return fmt.Errorf("put-records failed: %w", err)
			}

			return writeOutput(out)
		},
	}

	cmd.Flags().StringArrayVar(&records, "records", nil,
		"Records as a JSON list, a JSON object or Data=...,PartitionKey=... (repeatable; Data is binary, see --cli-binary-format)")
	cmd.Flags().StringVar(&streamARN, "stream-arn", "", "Stream arn")
	cmd.Flags().StringVar(&streamID, "stream-id", "", "Stream id")
	cmd.Flags().StringVar(&streamName, "stream-name", "", "Stream name")

	return cmd
}

// parseKinesisRecords reads one --records value: a JSON list of records, one
// record as a JSON object, or one in the key=value shorthand.
func parseKinesisRecords(raw string) ([]types.PutRecordsRequestEntry, error) {
	values := []json.RawMessage{json.RawMessage(raw)}

	if strings.HasPrefix(strings.TrimSpace(raw), "[") {
		if err := json.Unmarshal([]byte(raw), &values); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
	}

	entries := make([]types.PutRecordsRequestEntry, len(values))

	for i, value := range values {
		entry := reflect.ValueOf(&entries[i]).Elem()
		if err := cligen.SetFieldsFromKVWithBlobs(entry, string(value), decodeBlob); err != nil {
			return nil, fmt.Errorf("record: %w", err)
		}
	}

	return entries, nil
}
