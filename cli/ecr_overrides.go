package cli

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/spf13/cobra"
)

// ECROverrideCommands returns the ECR commands that no one operation maps to.
func ECROverrideCommands() []*cobra.Command {
	return []*cobra.Command{
		newECRGetLoginPasswordCmd(),
	}
}

// newECRGetLoginPasswordCmd prints the password of the authorization token, as
// the AWS CLI does for docker login --password-stdin.
func newECRGetLoginPasswordCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get-login-password",
		Short: "Print the password of docker login",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			client := ecr.NewFromConfig(cfg, func(o *ecr.Options) {
				o.BaseEndpoint = aws.String(endpointURL)
			})

			out, err := client.GetAuthorizationToken(cmd.Context(), &ecr.GetAuthorizationTokenInput{})
			if err != nil {
				return fmt.Errorf("get-login-password failed: %w", err)
			}

			if len(out.AuthorizationData) == 0 {
				return fmt.Errorf("get-login-password failed: no authorization data")
			}

			token, err := base64.StdEncoding.DecodeString(aws.ToString(out.AuthorizationData[0].AuthorizationToken))
			if err != nil {
				return fmt.Errorf("failed to decode the authorization token: %w", err)
			}

			_, password, ok := strings.Cut(string(token), ":")
			if !ok {
				return fmt.Errorf("get-login-password failed: the authorization token holds no password")
			}

			if _, err := fmt.Fprintln(os.Stdout, password); err != nil {
				return fmt.Errorf("failed to write the password: %w", err)
			}

			return nil
		},
	}
}
