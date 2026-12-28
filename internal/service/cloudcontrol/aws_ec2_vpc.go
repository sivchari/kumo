package cloudcontrol

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sivchari/kumo/internal/service/ec2"
)

// awsEC2VPC adapts AWS::EC2::VPC to kumo's EC2 storage. Only the fields
// kumo's storage actually persists are honoured; other CFN properties can
// be wired through ModifyVpcAttribute later without changing the wire shape.
type awsEC2VPC struct{}

func init() {
	registerDefaultHandler(&awsEC2VPC{})
}

// vpcProperties is the JSON shape AWS::EC2::VPC uses on the wire.
type vpcProperties struct {
	VpcID              string `json:"VpcId,omitempty"`
	CidrBlock          string `json:"CidrBlock,omitempty"`
	InstanceTenancy    string `json:"InstanceTenancy,omitempty"`
	EnableDNSHostnames bool   `json:"EnableDnsHostnames,omitempty"`
	EnableDNSSupport   bool   `json:"EnableDnsSupport,omitempty"`
}

func (*awsEC2VPC) TypeName() string { return "AWS::EC2::VPC" }

func (*awsEC2VPC) storage() (ec2.Storage, error) {
	return lookupStorage[ec2.Storage]("ec2")
}

func (h *awsEC2VPC) Create(ctx context.Context, desired []byte) (string, []byte, error) {
	var props vpcProperties
	if err := json.Unmarshal(desired, &props); err != nil {
		return "", nil, fmt.Errorf("invalid AWS::EC2::VPC properties: %w", err)
	}

	if props.CidrBlock == "" {
		return "", nil, errors.New("CidrBlock is required")
	}

	storage, err := h.storage()
	if err != nil {
		return "", nil, err
	}

	vpc, err := storage.CreateVpc(ctx, &ec2.CreateVpcRequest{
		CidrBlock:       props.CidrBlock,
		InstanceTenancy: props.InstanceTenancy,
	})
	if err != nil {
		return "", nil, err
	}

	defaults, err := describeVPCDefaults(ctx, storage)
	if err != nil {
		return "", nil, err
	}

	state, err := vpcStateJSON(vpc, defaults)
	if err != nil {
		return "", nil, err
	}

	return vpc.VpcID, state, nil
}

func (h *awsEC2VPC) Read(ctx context.Context, identifier string) ([]byte, error) {
	storage, err := h.storage()
	if err != nil {
		return nil, err
	}

	vpc, err := describeVPC(ctx, storage, identifier)
	if err != nil {
		return nil, err
	}

	defaults, err := describeVPCDefaults(ctx, storage)
	if err != nil {
		return nil, err
	}

	return vpcStateJSON(vpc, defaults)
}

// describeVPC returns the VPC the identifier names.
func describeVPC(ctx context.Context, storage ec2.Storage, identifier string) (*ec2.Vpc, error) {
	return describeOne(ctx, storage.DescribeVpcs, identifier, "vpc", "InvalidVpcID.NotFound")
}

// Update is read-back-only: the mutable VPC attributes (EnableDnsHostnames,
// EnableDnsSupport) ride a separate AWS API (ModifyVpcAttribute), not yet
// wired through Cloud Control's PatchDocument flow.
func (h *awsEC2VPC) Update(ctx context.Context, identifier string, _ []byte) ([]byte, error) {
	return h.Read(ctx, identifier)
}

func (h *awsEC2VPC) Delete(ctx context.Context, identifier string) error {
	storage, err := h.storage()
	if err != nil {
		return err
	}

	if _, err := describeVPC(ctx, storage, identifier); err != nil {
		return err
	}

	return storage.DeleteVpc(ctx, identifier)
}

func (h *awsEC2VPC) List(ctx context.Context) ([]ResourceDescription, error) {
	storage, err := h.storage()
	if err != nil {
		return nil, err
	}

	vpcs, err := storage.DescribeVpcs(ctx, nil)
	if err != nil {
		return nil, err
	}

	defaults, err := describeVPCDefaults(ctx, storage)
	if err != nil {
		return nil, err
	}

	out := make([]ResourceDescription, 0, len(vpcs))

	for _, v := range vpcs {
		props, err := vpcStateJSON(v, defaults)
		if err != nil {
			return nil, err
		}

		out = append(out, ResourceDescription{Identifier: v.VpcID, Properties: props})
	}

	return out, nil
}

// vpcDefaults are the IDs of the resources every VPC is created with, each
// keyed by VPC ID.
type vpcDefaults struct {
	securityGroups map[string]string
	networkACLs    map[string]string
}

// describeVPCDefaults returns the default resources of every VPC.
func describeVPCDefaults(ctx context.Context, storage ec2.Storage) (vpcDefaults, error) {
	defaults := vpcDefaults{securityGroups: map[string]string{}, networkACLs: map[string]string{}}

	groups, err := storage.DescribeSecurityGroups(ctx, nil, nil)
	if err != nil {
		return defaults, fmt.Errorf("failed to describe security groups: %w", err)
	}

	for _, g := range groups {
		if g.VpcID == "" || g.GroupName != ec2.DefaultSecurityGroupName {
			continue
		}

		// EC2 takes the smallest ID should a VPC hold several.
		if id, ok := defaults.securityGroups[g.VpcID]; !ok || g.GroupID < id {
			defaults.securityGroups[g.VpcID] = g.GroupID
		}
	}

	acls, err := storage.DescribeNetworkACLs(ctx, nil)
	if err != nil {
		return defaults, fmt.Errorf("failed to describe network ACLs: %w", err)
	}

	for _, a := range acls {
		if a.IsDefault {
			defaults.networkACLs[a.VpcID] = a.NetworkACLID
		}
	}

	return defaults, nil
}

// vpcStateJSON emits the full CloudFormation schema (null / empty defaults
// for what kumo doesn't model) because terraform-provider-awscc treats
// every Computed property as "must be known after apply".
func vpcStateJSON(v *ec2.Vpc, defaults vpcDefaults) ([]byte, error) {
	state := map[string]any{
		"VpcId":                 v.VpcID,
		"CidrBlock":             v.CidrBlock,
		"InstanceTenancy":       v.InstanceTenancy,
		"EnableDnsHostnames":    v.EnableDNSHostnames,
		"EnableDnsSupport":      v.EnableDNSSupport,
		"CidrBlockAssociations": v.AssociationIDs(),
		"DefaultNetworkAcl":     defaults.networkACLs[v.VpcID],
		"DefaultSecurityGroup":  defaults.securityGroups[v.VpcID],
		"Ipv6CidrBlocks":        []any{},
		resourceTagsField:       []any{},
	}

	return json.Marshal(state)
}
