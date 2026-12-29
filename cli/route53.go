package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	route53Types "github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/spf13/cobra"

	"github.com/sivchari/kumo/internal/cligen"
)

func newRoute53Cmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "route53",
		Short: "Route 53 commands",
	}

	cmd.AddCommand(
		newRoute53CreateHostedZoneCmd(),
		newRoute53ListHostedZonesCmd(),
		newRoute53GetHostedZoneCmd(),
		newRoute53UpdateHostedZoneCommentCmd(),
		newRoute53DeleteHostedZoneCmd(),
		newRoute53ChangeResourceRecordSetsCmd(),
		newRoute53ListResourceRecordSetsCmd(),
		newRoute53AssociateVPCWithHostedZoneCmd(),
		newRoute53DisassociateVPCFromHostedZoneCmd(),
		newRoute53ListHostedZonesByVPCCmd(),
		newRoute53GetHostedZoneCountCmd(),
		newRoute53ListTagsForResourcesCmd(),
	)

	return cmd
}

func newRoute53GetHostedZoneCountCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get-hosted-zone-count",
		Short: "Get the number of hosted zones",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			out, err := newRoute53Client(&cfg).GetHostedZoneCount(cmd.Context(), &route53.GetHostedZoneCountInput{})
			if err != nil {
				return fmt.Errorf("get-hosted-zone-count failed: %w", err)
			}

			return encodeJSON(out)
		},
	}
}

func newRoute53ListTagsForResourcesCmd() *cobra.Command {
	var resourceType string

	var resourceIDs []string

	cmd := &cobra.Command{
		Use:   "list-tags-for-resources",
		Short: "List the tags of up to ten resources",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			out, err := newRoute53Client(&cfg).ListTagsForResources(cmd.Context(), &route53.ListTagsForResourcesInput{
				ResourceType: route53Types.TagResourceType(resourceType),
				ResourceIds:  resourceIDs,
			})
			if err != nil {
				return fmt.Errorf("list-tags-for-resources failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&resourceType, "resource-type", "", "Resource type (hostedzone, healthcheck or healthchecksource)")
	cmd.Flags().StringSliceVar(&resourceIDs, "resource-ids", nil, "Resource IDs")

	return cmd
}

// parseRoute53VPC reads a --vpc value, in the JSON or the key=value form of the
// AWS CLI.
func parseRoute53VPC(value string) (*route53Types.VPC, error) {
	var vpc route53Types.VPC

	if strings.HasPrefix(strings.TrimSpace(value), "{") {
		if err := json.Unmarshal([]byte(value), &vpc); err != nil {
			return nil, fmt.Errorf("failed to parse vpc: %w", err)
		}

		return &vpc, nil
	}

	for pair := range strings.SplitSeq(value, ",") {
		key, val, found := strings.Cut(pair, "=")

		switch {
		case found && key == "VPCId":
			vpc.VPCId = aws.String(val)
		case found && key == "VPCRegion":
			vpc.VPCRegion = route53Types.VPCRegion(val)
		default:
			return nil, fmt.Errorf("failed to parse vpc %q: want VPCRegion=<region>,VPCId=<id>", value)
		}
	}

	return &vpc, nil
}

// route53VPCFlags are the flags of the commands that change the VPCs of a zone.
type route53VPCFlags struct {
	hostedZoneID, vpc, comment string
}

func (f *route53VPCFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.hostedZoneID, "hosted-zone-id", "", "Hosted zone ID")
	cmd.Flags().StringVar(&f.vpc, "vpc", "", "VPC (VPCRegion=<region>,VPCId=<id>, or JSON)")
	cmd.Flags().StringVar(&f.comment, "comment", "", "Comment about the request")
}

// parse returns the VPC and the comment of the flags, which is nil when not
// given.
func (f *route53VPCFlags) parse() (*route53Types.VPC, *string, error) {
	vpc, err := parseRoute53VPC(f.vpc)
	if err != nil {
		return nil, nil, err
	}

	if f.comment == "" {
		return vpc, nil, nil
	}

	return vpc, aws.String(f.comment), nil
}

func newRoute53AssociateVPCWithHostedZoneCmd() *cobra.Command {
	var flags route53VPCFlags

	cmd := &cobra.Command{
		Use:   "associate-vpc-with-hosted-zone",
		Short: "Associate a VPC with a private hosted zone",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			vpc, comment, err := flags.parse()
			if err != nil {
				return err
			}

			out, err := newRoute53Client(&cfg).AssociateVPCWithHostedZone(cmd.Context(), &route53.AssociateVPCWithHostedZoneInput{
				HostedZoneId: aws.String(flags.hostedZoneID),
				VPC:          vpc,
				Comment:      comment,
			})
			if err != nil {
				return fmt.Errorf("associate-vpc-with-hosted-zone failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	flags.register(cmd)

	return cmd
}

func newRoute53DisassociateVPCFromHostedZoneCmd() *cobra.Command {
	var flags route53VPCFlags

	cmd := &cobra.Command{
		Use:   "disassociate-vpc-from-hosted-zone",
		Short: "Disassociate a VPC from a private hosted zone",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			vpc, comment, err := flags.parse()
			if err != nil {
				return err
			}

			out, err := newRoute53Client(&cfg).DisassociateVPCFromHostedZone(cmd.Context(), &route53.DisassociateVPCFromHostedZoneInput{
				HostedZoneId: aws.String(flags.hostedZoneID),
				VPC:          vpc,
				Comment:      comment,
			})
			if err != nil {
				return fmt.Errorf("disassociate-vpc-from-hosted-zone failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	flags.register(cmd)

	return cmd
}

func newRoute53ListHostedZonesByVPCCmd() *cobra.Command {
	var vpcID, vpcRegion, nextToken string

	var maxItems int32

	cmd := &cobra.Command{
		Use:   "list-hosted-zones-by-vpc",
		Short: "List the private hosted zones of a VPC",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			input := &route53.ListHostedZonesByVPCInput{
				VPCId:     aws.String(vpcID),
				VPCRegion: route53Types.VPCRegion(vpcRegion),
			}
			if maxItems > 0 {
				input.MaxItems = aws.Int32(maxItems)
			}

			if nextToken != "" {
				input.NextToken = aws.String(nextToken)
			}

			out, err := cligen.Paginate(cmd.Context(), newRoute53Client(&cfg).ListHostedZonesByVPC, input, noPaginate)
			if err != nil {
				return fmt.Errorf("list-hosted-zones-by-vpc failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&vpcID, "vpc-id", "", "VPC ID")
	cmd.Flags().StringVar(&vpcRegion, "vpc-region", "", "VPC Region")
	cmd.Flags().Int32Var(&maxItems, "max-items", 0, "Maximum number of hosted zones")
	cmd.Flags().StringVar(&nextToken, "next-token", "", "Pagination token")

	return cmd
}

func newRoute53Client(cfg *aws.Config) *route53.Client {
	return route53.NewFromConfig(*cfg, func(o *route53.Options) {
		o.BaseEndpoint = aws.String(endpointURL)
	})
}

func newRoute53CreateHostedZoneCmd() *cobra.Command {
	var name, callerReference, hostedZoneConfigJSON, vpcValue string

	cmd := &cobra.Command{
		Use:   "create-hosted-zone",
		Short: "Create a hosted zone",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			input := &route53.CreateHostedZoneInput{
				Name:            aws.String(name),
				CallerReference: aws.String(callerReference),
			}

			if hostedZoneConfigJSON != "" {
				var hzConfig route53Types.HostedZoneConfig
				if err := json.Unmarshal([]byte(hostedZoneConfigJSON), &hzConfig); err != nil {
					return fmt.Errorf("failed to parse hosted-zone-config: %w", err)
				}

				input.HostedZoneConfig = &hzConfig
			}

			if vpcValue != "" {
				vpc, err := parseRoute53VPC(vpcValue)
				if err != nil {
					return err
				}

				input.VPC = vpc
			}

			out, err := newRoute53Client(&cfg).CreateHostedZone(cmd.Context(), input)
			if err != nil {
				return fmt.Errorf("create-hosted-zone failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&name, "name", "", "Domain name")
	cmd.Flags().StringVar(&callerReference, "caller-reference", "", "Unique string that identifies the request")
	cmd.Flags().StringVar(&hostedZoneConfigJSON, "hosted-zone-config", "", "Hosted zone config (JSON)")
	cmd.Flags().StringVar(&vpcValue, "vpc", "", "VPC of a private hosted zone (VPCRegion=<region>,VPCId=<id>, or JSON)")

	return cmd
}

func newRoute53ListHostedZonesCmd() *cobra.Command {
	var marker string

	var maxItems int32

	cmd := &cobra.Command{
		Use:   "list-hosted-zones",
		Short: "List hosted zones",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			input := &route53.ListHostedZonesInput{}
			if marker != "" {
				input.Marker = aws.String(marker)
			}

			if maxItems > 0 {
				input.MaxItems = aws.Int32(maxItems)
			}

			out, err := cligen.Paginate(cmd.Context(), newRoute53Client(&cfg).ListHostedZones, input, noPaginate)
			if err != nil {
				return fmt.Errorf("list-hosted-zones failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&marker, "marker", "", "Pagination marker")
	cmd.Flags().Int32Var(&maxItems, "max-items", 0, "Maximum number of hosted zones")

	return cmd
}

func newRoute53GetHostedZoneCmd() *cobra.Command {
	var id string

	cmd := &cobra.Command{
		Use:   "get-hosted-zone",
		Short: "Get a hosted zone",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			out, err := newRoute53Client(&cfg).GetHostedZone(cmd.Context(), &route53.GetHostedZoneInput{
				Id: aws.String(id),
			})
			if err != nil {
				return fmt.Errorf("get-hosted-zone failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&id, "id", "", "Hosted zone ID")

	return cmd
}

func newRoute53UpdateHostedZoneCommentCmd() *cobra.Command {
	var id, comment string

	cmd := &cobra.Command{
		Use:   "update-hosted-zone-comment",
		Short: "Replace the comment of a hosted zone",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			out, err := newRoute53Client(&cfg).UpdateHostedZoneComment(cmd.Context(), &route53.UpdateHostedZoneCommentInput{
				Id:      aws.String(id),
				Comment: aws.String(comment),
			})
			if err != nil {
				return fmt.Errorf("update-hosted-zone-comment failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&id, "id", "", "Hosted zone ID")
	cmd.Flags().StringVar(&comment, "comment", "", "New comment; the comment is deleted without one")

	return cmd
}

func newRoute53DeleteHostedZoneCmd() *cobra.Command {
	var id string

	cmd := &cobra.Command{
		Use:   "delete-hosted-zone",
		Short: "Delete a hosted zone",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			out, err := newRoute53Client(&cfg).DeleteHostedZone(cmd.Context(), &route53.DeleteHostedZoneInput{
				Id: aws.String(id),
			})
			if err != nil {
				return fmt.Errorf("delete-hosted-zone failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&id, "id", "", "Hosted zone ID")

	return cmd
}

func newRoute53ChangeResourceRecordSetsCmd() *cobra.Command {
	var hostedZoneID, changeBatchJSON string

	cmd := &cobra.Command{
		Use:   "change-resource-record-sets",
		Short: "Create, update, or delete resource record sets",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			var changeBatch route53Types.ChangeBatch
			if err := json.Unmarshal([]byte(changeBatchJSON), &changeBatch); err != nil {
				return fmt.Errorf("failed to parse change-batch: %w", err)
			}

			input := &route53.ChangeResourceRecordSetsInput{
				HostedZoneId: aws.String(hostedZoneID),
				ChangeBatch:  &changeBatch,
			}

			out, err := newRoute53Client(&cfg).ChangeResourceRecordSets(cmd.Context(), input)
			if err != nil {
				return fmt.Errorf("change-resource-record-sets failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&hostedZoneID, "hosted-zone-id", "", "Hosted zone ID")
	cmd.Flags().StringVar(&changeBatchJSON, "change-batch", "", "Change batch (JSON)")

	return cmd
}

func newRoute53ListResourceRecordSetsCmd() *cobra.Command {
	var hostedZoneID string

	cmd := &cobra.Command{
		Use:   "list-resource-record-sets",
		Short: "List resource record sets",
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			out, err := cligen.Paginate(cmd.Context(), newRoute53Client(&cfg).ListResourceRecordSets, &route53.ListResourceRecordSetsInput{
				HostedZoneId: aws.String(hostedZoneID),
			}, noPaginate)
			if err != nil {
				return fmt.Errorf("list-resource-record-sets failed: %w", err)
			}

			return encodeJSON(out)
		},
	}

	cmd.Flags().StringVar(&hostedZoneID, "hosted-zone-id", "", "Hosted zone ID")

	return cmd
}
