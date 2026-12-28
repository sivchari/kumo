package cli

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ram"
	ramTypes "github.com/aws/aws-sdk-go-v2/service/ram/types"
	"github.com/spf13/cobra"

	"github.com/sivchari/kumo/internal/cligen"
)

func newRAMCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ram",
		Short: "AWS Resource Access Manager commands",
	}

	cmd.AddCommand(
		newRAMCreateResourceShareCmd(),
		newRAMGetResourceSharesCmd(),
		newRAMUpdateResourceShareCmd(),
		newRAMDeleteResourceShareCmd(),
		newRAMAssociateResourceShareCmd(),
		newRAMDisassociateResourceShareCmd(),
		newRAMGetResourceShareAssociationsCmd(),
		newRAMListResourcesCmd(),
		newRAMListPrincipalsCmd(),
		newRAMTagResourceCmd(),
		newRAMUntagResourceCmd(),
		newRAMListPermissionsCmd(),
		newRAMGetPermissionCmd(),
		newRAMAssociateResourceSharePermissionCmd(),
		newRAMDisassociateResourceSharePermissionCmd(),
		newRAMListResourceSharePermissionsCmd(),
	)

	return cmd
}

// ramNoOutput is the result of a command that prints nothing.
type ramNoOutput struct{}

// newRAMCommand builds a command that prints what call returns, unless that is
// ramNoOutput.
func newRAMCommand(use, short string, call func(cmd *cobra.Command, client *ram.Client) (any, error)) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := newAWSConfig(cmd.Context())
			if err != nil {
				return err
			}

			client := ram.NewFromConfig(cfg, func(o *ram.Options) {
				o.BaseEndpoint = aws.String(endpointURL)
			})

			out, err := call(cmd, client)
			if err != nil {
				return fmt.Errorf("%s failed: %w", use, err)
			}

			if _, silent := out.(ramNoOutput); silent {
				return nil
			}

			return writeOutput(out)
		},
	}
}

// ramString returns nil for a flag that was not given.
func ramString(value string) *string {
	if value == "" {
		return nil
	}

	return aws.String(value)
}

// ramInt returns the value of the flag name, or nil when it was not given.
func ramInt(cmd *cobra.Command, name string, value int32) *int32 {
	if !cmd.Flags().Changed(name) {
		return nil
	}

	return aws.Int32(value)
}

func ramTags(raws []string) ([]ramTypes.Tag, error) {
	tags := make([]ramTypes.Tag, 0, len(raws))

	for _, raw := range raws {
		var tag ramTypes.Tag
		if err := cligen.SetFieldsFromKV(reflect.ValueOf(&tag).Elem(), raw); err != nil {
			return nil, fmt.Errorf("parse --tags: %w", err)
		}

		tags = append(tags, tag)
	}

	return tags, nil
}

// ramAllowExternalFlags is the --[no-]allow-external-principals pair.
type ramAllowExternalFlags struct {
	allow, refuse bool
}

func (f *ramAllowExternalFlags) add(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&f.allow, "allow-external-principals", false, "Allow principals outside the organization")
	cmd.Flags().BoolVar(&f.refuse, "no-allow-external-principals", false, "Refuse principals outside the organization")
	cmd.MarkFlagsMutuallyExclusive("allow-external-principals", "no-allow-external-principals")
}

// value returns what the flags ask for, or nil when neither was given.
func (f *ramAllowExternalFlags) value(cmd *cobra.Command) *bool {
	switch {
	case cmd.Flags().Changed("no-allow-external-principals"):
		return aws.Bool(!f.refuse)
	case cmd.Flags().Changed("allow-external-principals"):
		return aws.Bool(f.allow)
	default:
		return nil
	}
}

// ramPageFlags are the paging flags of the list commands.
type ramPageFlags struct {
	maxResults int32
	nextToken  string
}

func (p *ramPageFlags) add(cmd *cobra.Command) {
	cmd.Flags().Int32Var(&p.maxResults, "max-results", 0, "Maximum number of results")
	cmd.Flags().StringVar(&p.nextToken, "next-token", "", "Token of the next page")
}

func newRAMCreateResourceShareCmd() *cobra.Command {
	var (
		input         ram.CreateResourceShareInput
		name, token   string
		tags          []string
		configuration string
		external      ramAllowExternalFlags
	)

	cmd := newRAMCommand("create-resource-share", "Create a resource share",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			parsed, err := ramTags(tags)
			if err != nil {
				return nil, err
			}

			input.Name, input.ClientToken = aws.String(name), ramString(token)
			input.Tags, input.AllowExternalPrincipals = parsed, external.value(cmd)

			if configuration != "" {
				input.ResourceShareConfiguration = &ramTypes.ResourceShareConfiguration{}
				if err := cligen.SetFieldsFromKV(reflect.ValueOf(input.ResourceShareConfiguration).Elem(), configuration); err != nil {
					return nil, fmt.Errorf("parse --resource-share-configuration: %w", err)
				}
			}

			return client.CreateResourceShare(cmd.Context(), &input)
		})

	cmd.Flags().StringVar(&name, "name", "", "Resource share name")
	cmd.Flags().StringSliceVar(&input.ResourceArns, "resource-arns", nil, "Resource ARNs")
	cmd.Flags().StringSliceVar(&input.Principals, "principals", nil, "Principals")
	cmd.Flags().StringSliceVar(&input.PermissionArns, "permission-arns", nil, "Managed permission ARNs")
	cmd.Flags().StringSliceVar(&input.Sources, "sources", nil, "Source constraints")
	cmd.Flags().StringArrayVar(&tags, "tags", nil, "Tags (key=k,value=v, repeatable)")
	cmd.Flags().StringVar(&configuration, "resource-share-configuration", "",
		"Configuration (retainSharingOnAccountLeaveOrganization=true)")
	cmd.Flags().StringVar(&token, "client-token", "", "Idempotency token")
	external.add(cmd)

	return cmd
}

func newRAMGetResourceSharesCmd() *cobra.Command {
	var (
		input                                   ram.GetResourceSharesInput
		owner, name, status, permission, filter string
		version                                 int32
		paging                                  ramPageFlags
	)

	cmd := newRAMCommand("get-resource-shares", "List resource shares",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			input.ResourceOwner = ramTypes.ResourceOwner(owner)
			input.Name, input.PermissionArn = ramString(name), ramString(permission)
			input.ResourceShareStatus = ramTypes.ResourceShareStatus(status)
			input.PermissionVersion = ramInt(cmd, "permission-version", version)
			input.MaxResults, input.NextToken = ramInt(cmd, "max-results", paging.maxResults), ramString(paging.nextToken)

			if filter != "" {
				if err := json.Unmarshal([]byte(filter), &input.TagFilters); err != nil {
					return nil, fmt.Errorf("parse --tag-filters: %w", err)
				}
			}

			return cligen.Paginate(cmd.Context(), client.GetResourceShares, &input, noPaginate)
		})

	cmd.Flags().StringVar(&owner, "resource-owner", "", "SELF or OTHER-ACCOUNTS")
	cmd.Flags().StringSliceVar(&input.ResourceShareArns, "resource-share-arns", nil, "Resource share ARNs")
	cmd.Flags().StringVar(&name, "name", "", "Resource share name")
	cmd.Flags().StringVar(&status, "resource-share-status", "", "Resource share status")
	cmd.Flags().StringVar(&permission, "permission-arn", "", "Managed permission ARN")
	cmd.Flags().Int32Var(&version, "permission-version", 0, "Managed permission version")
	cmd.Flags().StringVar(&filter, "tag-filters", "", `Tag filters (JSON: [{"tagKey":"k","tagValues":["v"]}])`)
	paging.add(cmd)

	return cmd
}

func newRAMUpdateResourceShareCmd() *cobra.Command {
	var (
		arn, name, token string
		external         ramAllowExternalFlags
	)

	cmd := newRAMCommand("update-resource-share", "Update a resource share",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			return client.UpdateResourceShare(cmd.Context(), &ram.UpdateResourceShareInput{
				ResourceShareArn:        aws.String(arn),
				Name:                    ramString(name),
				AllowExternalPrincipals: external.value(cmd),
				ClientToken:             ramString(token),
			})
		})

	cmd.Flags().StringVar(&arn, "resource-share-arn", "", "Resource share ARN")
	cmd.Flags().StringVar(&name, "name", "", "New name")
	cmd.Flags().StringVar(&token, "client-token", "", "Idempotency token")
	external.add(cmd)

	return cmd
}

func newRAMDeleteResourceShareCmd() *cobra.Command {
	var arn, token string

	cmd := newRAMCommand("delete-resource-share", "Delete a resource share",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			return client.DeleteResourceShare(cmd.Context(), &ram.DeleteResourceShareInput{
				ResourceShareArn: aws.String(arn),
				ClientToken:      ramString(token),
			})
		})

	cmd.Flags().StringVar(&arn, "resource-share-arn", "", "Resource share ARN")
	cmd.Flags().StringVar(&token, "client-token", "", "Idempotency token")

	return cmd
}

// ramAssociationFlags are the flags of associate-resource-share and
// disassociate-resource-share.
type ramAssociationFlags struct {
	arn, token                     string
	principals, resources, sources []string
}

func (f *ramAssociationFlags) add(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.arn, "resource-share-arn", "", "Resource share ARN")
	cmd.Flags().StringSliceVar(&f.resources, "resource-arns", nil, "Resource ARNs")
	cmd.Flags().StringSliceVar(&f.principals, "principals", nil, "Principals")
	cmd.Flags().StringSliceVar(&f.sources, "sources", nil, "Source constraints")
	cmd.Flags().StringVar(&f.token, "client-token", "", "Idempotency token")
}

func newRAMAssociateResourceShareCmd() *cobra.Command {
	var f ramAssociationFlags

	cmd := newRAMCommand("associate-resource-share", "Add principals and resources to a resource share",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			return client.AssociateResourceShare(cmd.Context(), &ram.AssociateResourceShareInput{
				ResourceShareArn: aws.String(f.arn),
				ResourceArns:     f.resources,
				Principals:       f.principals,
				Sources:          f.sources,
				ClientToken:      ramString(f.token),
			})
		})

	f.add(cmd)

	return cmd
}

func newRAMDisassociateResourceShareCmd() *cobra.Command {
	var f ramAssociationFlags

	cmd := newRAMCommand("disassociate-resource-share", "Remove principals and resources from a resource share",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			return client.DisassociateResourceShare(cmd.Context(), &ram.DisassociateResourceShareInput{
				ResourceShareArn: aws.String(f.arn),
				ResourceArns:     f.resources,
				Principals:       f.principals,
				Sources:          f.sources,
				ClientToken:      ramString(f.token),
			})
		})

	f.add(cmd)

	return cmd
}

func newRAMGetResourceShareAssociationsCmd() *cobra.Command {
	var (
		input                             ram.GetResourceShareAssociationsInput
		kind, status, principal, resource string
		paging                            ramPageFlags
	)

	cmd := newRAMCommand("get-resource-share-associations", "List the associations of resource shares",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			input.AssociationType = ramTypes.ResourceShareAssociationType(kind)
			input.AssociationStatus = ramTypes.ResourceShareAssociationStatus(status)
			input.Principal, input.ResourceArn = ramString(principal), ramString(resource)
			input.MaxResults, input.NextToken = ramInt(cmd, "max-results", paging.maxResults), ramString(paging.nextToken)

			return cligen.Paginate(cmd.Context(), client.GetResourceShareAssociations, &input, noPaginate)
		})

	cmd.Flags().StringVar(&kind, "association-type", "", "PRINCIPAL, RESOURCE or SOURCE")
	cmd.Flags().StringSliceVar(&input.ResourceShareArns, "resource-share-arns", nil, "Resource share ARNs")
	cmd.Flags().StringVar(&status, "association-status", "", "Association status")
	cmd.Flags().StringVar(&principal, "principal", "", "Principal")
	cmd.Flags().StringVar(&resource, "resource-arn", "", "Resource ARN")
	paging.add(cmd)

	return cmd
}

func newRAMListResourcesCmd() *cobra.Command {
	var (
		input                                 ram.ListResourcesInput
		owner, principal, resourceType, scope string
		paging                                ramPageFlags
	)

	cmd := newRAMCommand("list-resources", "List shared resources",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			input.ResourceOwner = ramTypes.ResourceOwner(owner)
			input.Principal, input.ResourceType = ramString(principal), ramString(resourceType)
			input.ResourceRegionScope = ramTypes.ResourceRegionScopeFilter(scope)
			input.MaxResults, input.NextToken = ramInt(cmd, "max-results", paging.maxResults), ramString(paging.nextToken)

			return cligen.Paginate(cmd.Context(), client.ListResources, &input, noPaginate)
		})

	cmd.Flags().StringVar(&owner, "resource-owner", "", "SELF or OTHER-ACCOUNTS")
	cmd.Flags().StringSliceVar(&input.ResourceShareArns, "resource-share-arns", nil, "Resource share ARNs")
	cmd.Flags().StringSliceVar(&input.ResourceArns, "resource-arns", nil, "Resource ARNs")
	cmd.Flags().StringVar(&principal, "principal", "", "Principal")
	cmd.Flags().StringVar(&resourceType, "resource-type", "", "Resource type")
	cmd.Flags().StringVar(&scope, "resource-region-scope", "", "ALL, REGIONAL or GLOBAL")
	paging.add(cmd)

	return cmd
}

func newRAMListPrincipalsCmd() *cobra.Command {
	var (
		input                         ram.ListPrincipalsInput
		owner, resource, resourceType string
		paging                        ramPageFlags
	)

	cmd := newRAMCommand("list-principals", "List the principals of resource shares",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			input.ResourceOwner = ramTypes.ResourceOwner(owner)
			input.ResourceArn, input.ResourceType = ramString(resource), ramString(resourceType)
			input.MaxResults, input.NextToken = ramInt(cmd, "max-results", paging.maxResults), ramString(paging.nextToken)

			return cligen.Paginate(cmd.Context(), client.ListPrincipals, &input, noPaginate)
		})

	cmd.Flags().StringVar(&owner, "resource-owner", "", "SELF or OTHER-ACCOUNTS")
	cmd.Flags().StringSliceVar(&input.ResourceShareArns, "resource-share-arns", nil, "Resource share ARNs")
	cmd.Flags().StringSliceVar(&input.Principals, "principals", nil, "Principals")
	cmd.Flags().StringVar(&resource, "resource-arn", "", "Resource ARN")
	cmd.Flags().StringVar(&resourceType, "resource-type", "", "Resource type")
	paging.add(cmd)

	return cmd
}

func newRAMTagResourceCmd() *cobra.Command {
	var (
		share, resource string
		tags            []string
	)

	cmd := newRAMCommand("tag-resource", "Tag a resource share",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			parsed, err := ramTags(tags)
			if err != nil {
				return nil, err
			}

			_, err = client.TagResource(cmd.Context(), &ram.TagResourceInput{
				ResourceShareArn: ramString(share),
				ResourceArn:      ramString(resource),
				Tags:             parsed,
			})
			if err != nil {
				return nil, fmt.Errorf("failed to tag: %w", err)
			}

			return ramNoOutput{}, nil
		})

	cmd.Flags().StringVar(&share, "resource-share-arn", "", "Resource share ARN")
	cmd.Flags().StringVar(&resource, "resource-arn", "", "Managed permission ARN")
	cmd.Flags().StringArrayVar(&tags, "tags", nil, "Tags (key=k,value=v, repeatable)")

	return cmd
}

func newRAMUntagResourceCmd() *cobra.Command {
	var (
		share, resource string
		keys            []string
	)

	cmd := newRAMCommand("untag-resource", "Remove tags from a resource share",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			_, err := client.UntagResource(cmd.Context(), &ram.UntagResourceInput{
				ResourceShareArn: ramString(share),
				ResourceArn:      ramString(resource),
				TagKeys:          keys,
			})
			if err != nil {
				return nil, fmt.Errorf("failed to untag: %w", err)
			}

			return ramNoOutput{}, nil
		})

	cmd.Flags().StringVar(&share, "resource-share-arn", "", "Resource share ARN")
	cmd.Flags().StringVar(&resource, "resource-arn", "", "Managed permission ARN")
	cmd.Flags().StringSliceVar(&keys, "tag-keys", nil, "Tag keys")

	return cmd
}

func newRAMListPermissionsCmd() *cobra.Command {
	var (
		permissionType, resourceType, status, owner string
		paging                                      ramPageFlags
	)

	cmd := newRAMCommand("list-permissions", "List managed permissions",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			return client.ListPermissions(cmd.Context(), &ram.ListPermissionsInput{
				PermissionType:   ramTypes.PermissionTypeFilter(permissionType),
				PermissionStatus: ramTypes.PermissionStatus(status),
				ResourceOwner:    ramTypes.ResourceOwner(owner),
				ResourceType:     ramString(resourceType),
				MaxResults:       ramInt(cmd, "max-results", paging.maxResults),
				NextToken:        ramString(paging.nextToken),
			})
		})

	cmd.Flags().StringVar(&permissionType, "permission-type", "", "ALL, AWS_MANAGED or CUSTOMER_MANAGED")
	cmd.Flags().StringVar(&status, "permission-status", "", "Permission status, such as ATTACHABLE")
	cmd.Flags().StringVar(&owner, "resource-owner", "", "SELF or OTHER-ACCOUNTS")
	cmd.Flags().StringVar(&resourceType, "resource-type", "", "Resource type")
	paging.add(cmd)

	return cmd
}

func newRAMGetPermissionCmd() *cobra.Command {
	var (
		arn     string
		version int32
	)

	cmd := newRAMCommand("get-permission", "Get a managed permission",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			return client.GetPermission(cmd.Context(), &ram.GetPermissionInput{
				PermissionArn:     aws.String(arn),
				PermissionVersion: ramInt(cmd, "permission-version", version),
			})
		})

	cmd.Flags().StringVar(&arn, "permission-arn", "", "Managed permission ARN")
	cmd.Flags().Int32Var(&version, "permission-version", 0, "Managed permission version")

	return cmd
}

func newRAMAssociateResourceSharePermissionCmd() *cobra.Command {
	var (
		share, permission, token string
		version                  int32
		replace                  bool
	)

	cmd := newRAMCommand("associate-resource-share-permission", "Attach a managed permission to a resource share",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			return client.AssociateResourceSharePermission(cmd.Context(), &ram.AssociateResourceSharePermissionInput{
				ResourceShareArn:  aws.String(share),
				PermissionArn:     aws.String(permission),
				PermissionVersion: ramInt(cmd, "permission-version", version),
				Replace:           aws.Bool(replace),
				ClientToken:       ramString(token),
			})
		})

	cmd.Flags().StringVar(&share, "resource-share-arn", "", "Resource share ARN")
	cmd.Flags().StringVar(&permission, "permission-arn", "", "Managed permission ARN")
	cmd.Flags().Int32Var(&version, "permission-version", 0, "Managed permission version")
	cmd.Flags().BoolVar(&replace, "replace", false, "Replace the permission of the same resource type")
	cmd.Flags().StringVar(&token, "client-token", "", "Idempotency token")

	return cmd
}

func newRAMDisassociateResourceSharePermissionCmd() *cobra.Command {
	var share, permission, token string

	cmd := newRAMCommand("disassociate-resource-share-permission", "Remove a managed permission from a resource share",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			return client.DisassociateResourceSharePermission(cmd.Context(), &ram.DisassociateResourceSharePermissionInput{
				ResourceShareArn: aws.String(share),
				PermissionArn:    aws.String(permission),
				ClientToken:      ramString(token),
			})
		})

	cmd.Flags().StringVar(&share, "resource-share-arn", "", "Resource share ARN")
	cmd.Flags().StringVar(&permission, "permission-arn", "", "Managed permission ARN")
	cmd.Flags().StringVar(&token, "client-token", "", "Idempotency token")

	return cmd
}

func newRAMListResourceSharePermissionsCmd() *cobra.Command {
	var (
		share  string
		paging ramPageFlags
	)

	cmd := newRAMCommand("list-resource-share-permissions", "List the permissions of a resource share",
		func(cmd *cobra.Command, client *ram.Client) (any, error) {
			return client.ListResourceSharePermissions(cmd.Context(), &ram.ListResourceSharePermissionsInput{
				ResourceShareArn: aws.String(share),
				MaxResults:       ramInt(cmd, "max-results", paging.maxResults),
				NextToken:        ramString(paging.nextToken),
			})
		})

	cmd.Flags().StringVar(&share, "resource-share-arn", "", "Resource share ARN")
	paging.add(cmd)

	return cmd
}
