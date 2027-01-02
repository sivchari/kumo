// Package cli provides the kumo CLI for managing AWS resources on a kumo server.
package cli

import (
	"cmp"
	"context"
	"fmt"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/sivchari/kumo/internal/service"
)

// defaultRegion is the region the server emulates unless told otherwise.
const defaultRegion = "us-east-1"

// regionFromEnv returns the region to sign for when --region is not given.
func regionFromEnv() string {
	return cmp.Or(os.Getenv("AWS_REGION"), os.Getenv("AWS_DEFAULT_REGION"), defaultRegion)
}

var (
	endpointURL  string
	region       string
	queryFlag    string
	outputFormat string
	noPaginate   bool
	// cliBinaryFormat says how binary values given to commands are read.
	cliBinaryFormat binaryFormat
)

// NewRootCmd creates the root kumo CLI command.
func NewRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "kumo",
		Short: "Lightweight AWS CLI for kumo",
	}

	addGlobalFlags(cmd.PersistentFlags())

	cmd.AddCommand(
		newAmplifyCmd(),
		newAPIGatewayCmd(),
		newAPIGatewayV2Cmd(),
		newAppMeshCmd(),
		newAppSyncCmd(),
		newBackupCmd(),
		newCloudFrontCmd(),
		newLambdaCmd(),
		newRAMCmd(),
		newRoute53Cmd(),
		newS3Cmd(),
		newS3APICmd(),
		newSESv2Cmd(),
	)

	cmd.AddCommand(generatedCmds()...)

	rejectUnexpectedArgs(cmd)

	return cmd
}

// generatedCmds returns the commands of the services covered by cli-gen (see
// internal/cligen and `make cli-gen`).
func generatedCmds() []*cobra.Command {
	return []*cobra.Command{
		newACMCmd(),
		newACMPCACmd(),
		newAthenaCmd(),
		newAutoScalingCmd(),
		newBudgetsCmd(),
		newCloudFormationCmd(),
		newCloudWatchCmd(),
		newCognitoIDPCmd(),
		newDynamoDBCmd(),
		newDynamoDBStreamsCmd(),
		newEC2Cmd(),
		newECRCmd(),
		newECSCmd(),
		newELBv2Cmd(),
		newEventsCmd(),
		newFirehoseCmd(),
		newGlueCmd(),
		newIAMCmd(),
		newKMSCmd(),
		newKinesisCmd(),
		newLogsCmd(),
		newRoute53ResolverCmd(),
		newSecretsManagerCmd(),
		newSFNCmd(),
		newSNSCmd(),
		newSQSCmd(),
		newSSMCmd(),
		newSTSCmd(),
	}
}

// addGlobalFlags defines the flags that every command accepts.
func addGlobalFlags(flags *pflag.FlagSet) {
	flags.StringVar(&endpointURL, "endpoint-url", service.BaseURL(), "kumo endpoint URL (default follows KUMO_HOST / KUMO_PORT)")
	flags.StringVar(&region, "region", regionFromEnv(),
		"AWS region (default follows AWS_REGION / AWS_DEFAULT_REGION)")
	flags.StringVar(&queryFlag, "query", "", "JMESPath query (limited support)")
	flags.StringVar(&outputFormat, "output", "", "Output format (json|text)")
	flags.BoolVar(&noPaginate, "no-paginate", false, "Print the first page only of a paginated result")
	addBinaryFormatFlag(flags)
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
