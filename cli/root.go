// Package cli provides the kumo CLI for managing AWS resources on a kumo server.
package cli

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/spf13/cobra"

	"github.com/sivchari/kumo/internal/service"
)

var (
	endpointURL  string
	region       string
	queryFlag    string
	outputFormat string
)

// NewRootCmd creates the root kumo CLI command.
func NewRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "kumo",
		Short: "Lightweight AWS CLI for kumo",
	}

	cmd.PersistentFlags().StringVar(&endpointURL, "endpoint-url", service.BaseURL(), "kumo endpoint URL (default follows KUMO_HOST / KUMO_PORT)")
	cmd.PersistentFlags().StringVar(&region, "region", "ap-northeast-1", "AWS region")
	cmd.PersistentFlags().StringVar(&queryFlag, "query", "", "JMESPath query (limited support)")
	cmd.PersistentFlags().StringVar(&outputFormat, "output", "", "Output format (json|text)")

	cmd.AddCommand(
		newAmplifyCmd(),
		newAPIGatewayCmd(),
		newAPIGatewayV2Cmd(),
		newAppMeshCmd(),
		newAppSyncCmd(),
		newBackupCmd(),
		newCloudFrontCmd(),
		newLambdaCmd(),
		newRoute53Cmd(),
		newS3Cmd(),
		newS3APICmd(),
		newSESv2Cmd(),
	)

	// Services covered by cli-gen (see internal/cligen and `make cli-gen`).
	cmd.AddCommand(
		newACMCmd(),
		newACMPCACmd(),
		newAthenaCmd(),
		newAutoScalingCmd(),
		newBudgetsCmd(),
		newCloudFormationCmd(),
		newCloudWatchCmd(),
		newDynamoDBCmd(),
		newDynamoDBStreamsCmd(),
		newEC2Cmd(),
		newECRCmd(),
		newECSCmd(),
		newEventsCmd(),
		newFirehoseCmd(),
		newIAMCmd(),
		newKMSCmd(),
		newKinesisCmd(),
		newLogsCmd(),
		newSecretsManagerCmd(),
		newSFNCmd(),
		newSNSCmd(),
		newSQSCmd(),
		newSSMCmd(),
		newSTSCmd(),
	)

	rejectUnexpectedArgs(cmd)

	return cmd
}

func newAWSConfig(ctx context.Context) (aws.Config, error) {
	cfg, err := config.LoadDefaultConfig(ctx,
		config.WithRegion(region),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider("test", "test", "")),
	)
	if err != nil {
		return aws.Config{}, fmt.Errorf("failed to load config: %w", err)
	}

	return cfg, nil
}
