package cloudcontrol

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sivchari/kumo/internal/service/ec2"
)

// awsEC2Subnet adapts AWS::EC2::Subnet to the EC2 storage. Like
// awsEC2VPC, only the fields kumo's storage actually persists are
// honoured today; the rest can be added without changing the wire shape.
type awsEC2Subnet struct{}

func init() {
	registerDefaultHandler(&awsEC2Subnet{})
}

// subnetProperties is the JSON shape AWS::EC2::Subnet uses on the wire.
type subnetProperties struct {
	SubnetID            string `json:"SubnetId,omitempty"`
	VpcID               string `json:"VpcId,omitempty"`
	CidrBlock           string `json:"CidrBlock,omitempty"`
	AvailabilityZone    string `json:"AvailabilityZone,omitempty"`
	AvailabilityZoneID  string `json:"AvailabilityZoneId,omitempty"`
	MapPublicIPOnLaunch bool   `json:"MapPublicIpOnLaunch,omitempty"`
}

func (*awsEC2Subnet) TypeName() string { return "AWS::EC2::Subnet" }

func (*awsEC2Subnet) storage() (ec2.Storage, error) {
	return lookupStorage[ec2.Storage]("ec2")
}

func (h *awsEC2Subnet) Create(ctx context.Context, desired []byte) (string, []byte, error) {
	var props subnetProperties
	if err := json.Unmarshal(desired, &props); err != nil {
		return "", nil, fmt.Errorf("invalid AWS::EC2::Subnet properties: %w", err)
	}

	if props.VpcID == "" {
		return "", nil, errors.New("VpcId is required")
	}

	if props.CidrBlock == "" {
		return "", nil, errors.New("CidrBlock is required")
	}

	storage, err := h.storage()
	if err != nil {
		return "", nil, err
	}

	region, _ := ctx.Value(signedRegionKey{}).(string)

	subnet, err := storage.CreateSubnet(ctx, &ec2.CreateSubnetRequest{
		VpcID:              props.VpcID,
		CidrBlock:          props.CidrBlock,
		AvailabilityZone:   props.AvailabilityZone,
		AvailabilityZoneID: props.AvailabilityZoneID,
		Region:             region,
	})
	if err != nil {
		return "", nil, err
	}

	associations, err := networkACLAssociationIDs(ctx, storage)
	if err != nil {
		return "", nil, err
	}

	state, err := subnetStateJSON(subnet, associations[subnet.SubnetID])
	if err != nil {
		return "", nil, err
	}

	return subnet.SubnetID, state, nil
}

func (h *awsEC2Subnet) Read(ctx context.Context, identifier string) ([]byte, error) {
	storage, err := h.storage()
	if err != nil {
		return nil, err
	}

	subnet, err := describeSubnet(ctx, storage, identifier)
	if err != nil {
		return nil, err
	}

	associations, err := networkACLAssociationIDs(ctx, storage)
	if err != nil {
		return nil, err
	}

	return subnetStateJSON(subnet, associations[subnet.SubnetID])
}

// describeSubnet returns the subnet the identifier names.
func describeSubnet(ctx context.Context, storage ec2.Storage, identifier string) (*ec2.Subnet, error) {
	return describeOne(ctx, storage.DescribeSubnets, identifier, "subnet", "InvalidSubnetID.NotFound")
}

func (h *awsEC2Subnet) Update(ctx context.Context, identifier string, _ []byte) ([]byte, error) {
	return h.Read(ctx, identifier)
}

func (h *awsEC2Subnet) Delete(ctx context.Context, identifier string) error {
	storage, err := h.storage()
	if err != nil {
		return err
	}

	if _, err := describeSubnet(ctx, storage, identifier); err != nil {
		return err
	}

	return storage.DeleteSubnet(ctx, identifier)
}

func (h *awsEC2Subnet) List(ctx context.Context) ([]ResourceDescription, error) {
	storage, err := h.storage()
	if err != nil {
		return nil, err
	}

	subnets, err := storage.DescribeSubnets(ctx, nil)
	if err != nil {
		return nil, err
	}

	associations, err := networkACLAssociationIDs(ctx, storage)
	if err != nil {
		return nil, err
	}

	out := make([]ResourceDescription, 0, len(subnets))

	for _, s := range subnets {
		props, err := subnetStateJSON(s, associations[s.SubnetID])
		if err != nil {
			return nil, err
		}

		out = append(out, ResourceDescription{Identifier: s.SubnetID, Properties: props})
	}

	return out, nil
}

// networkACLAssociationIDs returns the network ACL association ID of each
// subnet, keyed by subnet ID.
func networkACLAssociationIDs(ctx context.Context, storage ec2.Storage) (map[string]string, error) {
	acls, err := storage.DescribeNetworkACLs(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to describe network ACLs: %w", err)
	}

	ids := make(map[string]string)

	for _, acl := range acls {
		for _, a := range acl.Associations {
			ids[a.SubnetID] = a.NetworkACLAssociationID
		}
	}

	return ids, nil
}

// subnetStateJSON emits the full CloudFormation schema (null / empty
// defaults for what kumo doesn't model) because terraform-provider-awscc
// requires every Computed property to be resolved after apply.
func subnetStateJSON(s *ec2.Subnet, networkACLAssociationID string) ([]byte, error) {
	state := map[string]any{
		"SubnetId":                      s.SubnetID,
		"VpcId":                         s.VpcID,
		"CidrBlock":                     s.CidrBlock,
		"AvailabilityZone":              s.AvailabilityZone,
		"AvailabilityZoneId":            s.AvailabilityZoneID(),
		"AvailableIpAddressCount":       s.AvailableIPAddressCount,
		"AssignIpv6AddressOnCreation":   s.AssignIPv6AddressOnCreation,
		"EnableDns64":                   false,
		"Ipv4IpamPoolId":                nil,
		"Ipv4NetmaskLength":             nil,
		"Ipv6CidrBlock":                 nil,
		"Ipv6CidrBlocks":                []any{},
		"Ipv6IpamPoolId":                nil,
		"Ipv6Native":                    false,
		"Ipv6NetmaskLength":             nil,
		"MapPublicIpOnLaunch":           s.MapPublicIPOnLaunch,
		"NetworkAclAssociationId":       networkACLAssociationID,
		"OutpostArn":                    nil,
		"PrivateDnsNameOptionsOnLaunch": nil,
		resourceTagsField:               []any{},
	}

	return json.Marshal(state)
}
