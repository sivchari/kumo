package ec2

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/sivchari/kumo/internal/storage"
)

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// Error codes.
const (
	errCodeInvalidInstanceIDNotFound        = "InvalidInstanceID.NotFound"
	errCodeInvalidGroupNotFound             = "InvalidGroup.NotFound"
	errCodeInvalidGroupDuplicate            = "InvalidGroup.Duplicate"
	errCodeInvalidKeyPairNotFound           = "InvalidKeyPair.NotFound"
	errCodeInvalidVpcIDNotFound             = "InvalidVpcID.NotFound"
	errCodeDependencyViolation              = "DependencyViolation"
	errCodeInvalidSubnetIDNotFound          = "InvalidSubnetID.NotFound"
	errCodeInvalidInternetGatewayIDNotFound = "InvalidInternetGatewayID.NotFound"
	errCodeInvalidRouteTableIDNotFound      = "InvalidRouteTableID.NotFound"
)

// stateAvailable is the resource State value most EC2 resources (VPCs,
// subnets, internet gateways, route tables) report once created, since
// kumo executes every mutation synchronously.
const stateAvailable = "available"

// Instance state codes.
const (
	InstanceStatePending      = 0
	InstanceStateRunning      = 16
	InstanceStateShuttingDown = 32
	InstanceStateTerminated   = 48
	InstanceStateStopping     = 64
	InstanceStateStopped      = 80
)

// Instance state names.
const (
	InstanceStateNamePending      = "pending"
	InstanceStateNameRunning      = "running"
	InstanceStateNameShuttingDown = "shutting-down"
	InstanceStateNameTerminated   = "terminated"
	InstanceStateNameStopping     = "stopping"
	InstanceStateNameStopped      = "stopped"
)

// Storage defines the EC2 storage interface.
type Storage interface {
	// Instance operations
	RunInstances(ctx context.Context, req *RunInstancesRequest) ([]*Instance, string, error)
	TerminateInstances(ctx context.Context, instanceIDs []string) ([]InstanceStateChange, error)
	DescribeInstances(ctx context.Context, instanceIDs []string) ([]*Reservation, error)
	StartInstances(ctx context.Context, instanceIDs []string) ([]InstanceStateChange, error)
	StopInstances(ctx context.Context, instanceIDs []string) ([]InstanceStateChange, error)
	RebootInstances(ctx context.Context, instanceIDs []string) error
	ModifyInstanceAttribute(ctx context.Context, instanceID string, update *InstanceAttributeUpdate) error
	DescribeInstanceAttribute(ctx context.Context, instanceID string) (*Instance, error)
	MonitorInstances(ctx context.Context, instanceIDs []string, enable bool) ([]InstanceMonitoring, error)
	DescribeInstanceCreditSpecifications(ctx context.Context, instanceIDs []string) ([]InstanceCreditSpecification, error)
	ModifyInstanceCreditSpecification(ctx context.Context, updates []InstanceCreditSpecification) ([]string, []CreditSpecificationFailure)
	ModifyInstanceMetadataOptions(ctx context.Context, instanceID string, update InstanceMetadata) (*Instance, error)

	// Security Group operations
	CreateSecurityGroup(ctx context.Context, req *CreateSecurityGroupRequest) (*SecurityGroup, error)
	DeleteSecurityGroup(ctx context.Context, groupID, groupName string) error
	AuthorizeSecurityGroupIngress(ctx context.Context, groupID, groupName string, permissions []IPPermission) error
	AuthorizeSecurityGroupEgress(ctx context.Context, groupID string, permissions []IPPermission) error
	RevokeSecurityGroupIngress(ctx context.Context, groupID, groupName string, permissions []IPPermission) error
	RevokeSecurityGroupEgress(ctx context.Context, groupID string, permissions []IPPermission) error
	DescribeSecurityGroups(ctx context.Context, groupIDs, groupNames []string) ([]*SecurityGroup, error)
	AuthorizeSecurityGroupRules(ctx context.Context, groupID, groupName string, egress bool, permissions []IPPermission, tags []Tag) ([]*SecurityGroupRule, error)
	RevokeSecurityGroupRules(ctx context.Context, groupID, groupName string, egress bool, permissions []IPPermission, ruleIDs []string) ([]*SecurityGroupRule, error)
	RevokeSecurityGroupRulesDetailed(ctx context.Context, groupID, groupName string, egress bool, permissions []IPPermission, ruleIDs []string) (*RevokeResult, error)
	DescribeSecurityGroupRules(ctx context.Context) ([]*SecurityGroupRule, error)

	// Key Pair operations
	CreateKeyPair(ctx context.Context, keyName, keyType string) (*KeyPair, error)
	DeleteKeyPair(ctx context.Context, keyName, keyPairID string) error
	DescribeKeyPairs(ctx context.Context, keyNames, keyPairIDs []string) ([]*KeyPair, error)
	ImportKeyPair(ctx context.Context, keyName string, material []byte, tags []Tag) (*KeyPair, error)

	// VPC operations
	CreateVpc(ctx context.Context, req *CreateVpcRequest) (*Vpc, error)
	DeleteVpc(ctx context.Context, vpcID string) error
	AssociateVpcCidrBlock(ctx context.Context, vpcID, cidr string) (*VpcCidrBlockAssociation, error)
	DisassociateVpcCidrBlock(ctx context.Context, associationID string) (string, *VpcCidrBlockAssociation, error)
	DescribeVpcs(ctx context.Context, vpcIDs []string) ([]*Vpc, error)
	ModifyVpcAttribute(ctx context.Context, vpcID string, updates VpcAttributeUpdates) error

	// Subnet operations
	CreateSubnet(ctx context.Context, req *CreateSubnetRequest) (*Subnet, error)
	DeleteSubnet(ctx context.Context, subnetID string) error
	DescribeSubnets(ctx context.Context, subnetIDs []string) ([]*Subnet, error)
	ModifySubnetAttribute(ctx context.Context, subnetID string, updates SubnetAttributeUpdates) error

	// Internet Gateway operations
	CreateInternetGateway(ctx context.Context, req *CreateInternetGatewayRequest) (*InternetGateway, error)
	AttachInternetGateway(ctx context.Context, igwID, vpcID string) error
	DetachInternetGateway(ctx context.Context, igwID, vpcID string) error
	DeleteInternetGateway(ctx context.Context, igwID string) error
	DescribeInternetGateways(ctx context.Context, igwIDs []string) ([]*InternetGateway, error)
	CreateEgressOnlyInternetGateway(ctx context.Context, req *CreateEgressOnlyInternetGatewayRequest) (*EgressOnlyInternetGateway, error)
	DeleteEgressOnlyInternetGateway(ctx context.Context, id string) error
	DescribeEgressOnlyInternetGateways(ctx context.Context, ids []string) ([]*EgressOnlyInternetGateway, error)

	// Route Table operations
	CreateRouteTable(ctx context.Context, req *CreateRouteTableRequest) (*RouteTable, error)
	CreateRoute(ctx context.Context, req *CreateRouteRequest) error
	AssociateRouteTable(ctx context.Context, req *AssociateRouteTableRequest) (string, error)
	DescribeRouteTables(ctx context.Context, rtbIDs []string) ([]*RouteTable, error)
	DeleteRouteTable(ctx context.Context, routeTableID string) error
	DeleteRoute(ctx context.Context, routeTableID, destination string) error
	ReplaceRoute(ctx context.Context, req *ReplaceRouteRequest) error
	DisassociateRouteTable(ctx context.Context, associationID string) error
	ReplaceRouteTableAssociation(ctx context.Context, associationID, routeTableID string) (string, error)

	// Network ACL operations
	CreateNetworkACL(ctx context.Context, vpcID string, tags []Tag, opts ...NetworkACLOption) (*NetworkACL, error)
	DeleteNetworkACL(ctx context.Context, networkACLID string) error
	DescribeNetworkACLs(ctx context.Context, networkACLIDs []string) ([]*NetworkACL, error)
	CreateNetworkACLEntry(ctx context.Context, networkACLID string, entry *NetworkACLEntry) error
	ReplaceNetworkACLEntry(ctx context.Context, networkACLID string, entry *NetworkACLEntry) error
	DeleteNetworkACLEntry(ctx context.Context, networkACLID string, ruleNumber int, egress bool) error
	ReplaceNetworkACLAssociation(ctx context.Context, associationID, networkACLID string) (string, error)

	// NAT Gateway operations
	CreateNatGateway(ctx context.Context, req *CreateNatGatewayRequest) (*NatGateway, error)
	DescribeNatGateways(ctx context.Context, natgwIDs []string) ([]*NatGateway, error)
	DeleteNatGateway(ctx context.Context, id string) error

	// Tag operations
	CreateTags(ctx context.Context, resourceIDs []string, tags []Tag) error
	DeleteTags(ctx context.Context, resourceIDs []string, tags []Tag) error
	DescribeTags(ctx context.Context, filters map[string][]string) ([]TagDescription, error)

	// Elastic IP address operations
	AllocateAddress(ctx context.Context, req *AllocateAddressRequest) (*Address, error)
	ReleaseAddress(ctx context.Context, allocationID, publicIP, networkBorderGroup string) error
	AssociateAddress(ctx context.Context, req *AssociateAddressRequest) (string, error)
	DisassociateAddress(ctx context.Context, associationID, publicIP string) error
	DescribeAddresses(ctx context.Context, allocationIDs, publicIPs []string) ([]*Address, error)

	// VPC endpoint operations
	CreateVpcEndpoint(ctx context.Context, req *CreateVpcEndpointRequest) (*VpcEndpoint, error)
	ModifyVpcEndpoint(ctx context.Context, req *ModifyVpcEndpointRequest) error
	DeleteVpcEndpoints(ctx context.Context, ids []string) []string
	DescribeVpcEndpoints(ctx context.Context, ids []string) ([]*VpcEndpoint, error)
	DescribePrefixLists(ctx context.Context, region string, ids []string) ([]*PrefixList, error)

	// Network interface operations
	CreateNetworkInterface(ctx context.Context, req *CreateNetworkInterfaceRequest) (*NetworkInterface, error)
	DeleteNetworkInterface(ctx context.Context, id string) error
	DescribeNetworkInterfaces(ctx context.Context, ids []string) ([]*NetworkInterface, error)

	// EBS volume operations
	CreateVolume(ctx context.Context, req *CreateVolumeRequest) (*Volume, error)
	DeleteVolume(ctx context.Context, id string) error
	DescribeVolumes(ctx context.Context, ids []string) ([]*Volume, error)
	AttachVolume(ctx context.Context, volumeID, instanceID, device string) (*VolumeAttachment, error)
	DetachVolume(ctx context.Context, volumeID, instanceID, device string) (*VolumeAttachment, error)

	// EBS snapshot operations
	CreateSnapshot(ctx context.Context, req *CreateSnapshotRequest) (*Snapshot, error)
	DeleteSnapshot(ctx context.Context, id string) error
	DescribeSnapshots(ctx context.Context, req *DescribeSnapshotsRequest) ([]*Snapshot, error)

	// Launch template operations
	CreateLaunchTemplate(ctx context.Context, in *NewLaunchTemplate) (*LaunchTemplate, error)
	CreateLaunchTemplateVersion(ctx context.Context, in *NewLaunchTemplateVersion) (*LaunchTemplate, *LaunchTemplateVersion, error)
	DescribeLaunchTemplates(ctx context.Context, ids, names []string) ([]*LaunchTemplate, error)
	ModifyLaunchTemplate(ctx context.Context, ref LaunchTemplateRef, client ClientRequest) (*LaunchTemplate, error)
	DeleteLaunchTemplate(ctx context.Context, ref LaunchTemplateRef) (*LaunchTemplate, error)
	DeleteLaunchTemplateVersions(ctx context.Context, ref LaunchTemplateRef, numbers []int64) (t *LaunchTemplate, deleted, missing []int64, err error)
	ResolveLaunchTemplate(ctx context.Context, ref LaunchTemplateRef) (*ResolvedLaunchTemplate, error)
}

// InstanceStateChange represents an instance state change.
type InstanceStateChange struct {
	InstanceID    string
	CurrentState  InstanceState
	PreviousState InstanceState
}

// Reservation represents a group of instances launched together.
type Reservation struct {
	ReservationID string
	OwnerID       string
	Instances     []*Instance
}

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu               sync.RWMutex                `json:"-"`
	Instances        map[string]*Instance        `json:"instances"`
	Reservations     map[string]*Reservation     `json:"reservations"`
	SecurityGroups   map[string]*SecurityGroup   `json:"securityGroups"`
	KeyPairs         map[string]*KeyPair         `json:"keyPairs"`
	Vpcs             map[string]*Vpc             `json:"vpcs"`
	Subnets          map[string]*Subnet          `json:"subnets"`
	InternetGateways map[string]*InternetGateway `json:"internetGateways"`
	RouteTables      map[string]*RouteTable      `json:"routeTables"`
	NatGateways      map[string]*NatGateway      `json:"natGateways"`
	// NetworkACLs are the network ACLs, by ID.
	NetworkACLs map[string]*NetworkACL `json:"networkAcls"`
	// Addresses are the Elastic IP addresses, by allocation ID.
	Addresses map[string]*Address `json:"addresses"`
	// NetworkInterfaces are the elastic network interfaces, by ID.
	NetworkInterfaces map[string]*NetworkInterface `json:"networkInterfaces"`
	// Volumes are the EBS volumes, by ID.
	Volumes map[string]*Volume `json:"volumes"`
	// Snapshots are the EBS snapshots, by ID.
	Snapshots map[string]*Snapshot `json:"snapshots"`
	// LaunchTemplates are the launch templates, by ID.
	LaunchTemplates map[string]*LaunchTemplate `json:"launchTemplates"`
	// LaunchTemplateClaims are the client tokens of launch template requests.
	LaunchTemplateClaims map[string]launchTemplateClaim `json:"launchTemplateClaims"`
	// VpcEndpoints are the VPC endpoints, by ID.
	VpcEndpoints map[string]*VpcEndpoint `json:"vpcEndpoints"`
	// EgressOnlyInternetGateways are the egress-only internet gateways, by ID.
	EgressOnlyInternetGateways map[string]*EgressOnlyInternetGateway `json:"egressOnlyInternetGateways"`
	// DeletedRouteTargets are the IDs of the deleted resources that routes
	// may still target.
	DeletedRouteTargets map[string]bool `json:"deletedRouteTargets"`
	dataDir             string
	region              string
}

// NewMemoryStorage creates a new in-memory EC2 storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		Instances:        make(map[string]*Instance),
		Reservations:     make(map[string]*Reservation),
		SecurityGroups:   make(map[string]*SecurityGroup),
		KeyPairs:         make(map[string]*KeyPair),
		Vpcs:             make(map[string]*Vpc),
		Subnets:          make(map[string]*Subnet),
		InternetGateways: make(map[string]*InternetGateway),
		RouteTables:      make(map[string]*RouteTable),
		NatGateways:      make(map[string]*NatGateway),
		NetworkACLs:      make(map[string]*NetworkACL),

		Addresses:         make(map[string]*Address),
		NetworkInterfaces: make(map[string]*NetworkInterface),
		Volumes:           make(map[string]*Volume),
		Snapshots:         make(map[string]*Snapshot),
		region:            regionFromEnv(),

		LaunchTemplates:      make(map[string]*LaunchTemplate),
		LaunchTemplateClaims: make(map[string]launchTemplateClaim),
		VpcEndpoints:         make(map[string]*VpcEndpoint),
		DeletedRouteTargets:  make(map[string]bool),

		EgressOnlyInternetGateways: make(map[string]*EgressOnlyInternetGateway),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "ec2", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (m *MemoryStorage) MarshalJSON() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(m)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (m *MemoryStorage) UnmarshalJSON(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(m)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	m.Instances = nonNilMap(m.Instances)
	m.Reservations = nonNilMap(m.Reservations)
	m.SecurityGroups = nonNilMap(m.SecurityGroups)
	m.KeyPairs = nonNilMap(m.KeyPairs)
	m.Vpcs = nonNilMap(m.Vpcs)
	m.Subnets = nonNilMap(m.Subnets)
	m.InternetGateways = nonNilMap(m.InternetGateways)
	m.RouteTables = nonNilMap(m.RouteTables)
	m.NatGateways = nonNilMap(m.NatGateways)
	m.NetworkACLs = nonNilMap(m.NetworkACLs)
	m.Addresses = nonNilMap(m.Addresses)
	m.NetworkInterfaces = nonNilMap(m.NetworkInterfaces)
	m.Volumes = nonNilMap(m.Volumes)
	m.Snapshots = nonNilMap(m.Snapshots)
	m.LaunchTemplates = nonNilMap(m.LaunchTemplates)
	m.LaunchTemplateClaims = nonNilMap(m.LaunchTemplateClaims)
	m.VpcEndpoints = nonNilMap(m.VpcEndpoints)
	m.EgressOnlyInternetGateways = nonNilMap(m.EgressOnlyInternetGateways)
	m.DeletedRouteTargets = nonNilMap(m.DeletedRouteTargets)

	for _, template := range m.LaunchTemplates {
		if template != nil && template.Versions == nil {
			template.Versions = make(map[int64]*LaunchTemplateVersion)
		}
	}

	// Before the main route tables, whose local routes follow the blocks.
	m.ensureVpcAssociationsLocked()
	m.releaseStaleAddressesLocked()
	// Before the rule IDs, which the rules of an added group need.
	m.ensureDefaultSecurityGroupsLocked()
	m.ensureRuleIDsLocked()
	m.linkReservationsLocked()
	m.migrateRoutesLocked()
	m.migrateAssociationsLocked()
	m.ensureMainRouteTablesLocked()
	m.ensureDefaultNetworkACLsLocked()
	// Before the addresses of the subnets are counted.
	m.ensureNatInterfacesLocked()
	m.countSubnetAddressesLocked()

	return nil
}

// linkReservationsLocked makes each reservation hold the instances themselves.
// Loading decodes them as copies, which the operations on an instance would not
// reach. The caller must hold the lock.
func (m *MemoryStorage) linkReservationsLocked() {
	for _, r := range m.Reservations {
		for i, inst := range r.Instances {
			if current, ok := m.Instances[inst.InstanceID]; ok {
				r.Instances[i] = current
			}
		}
	}
}

// nonNilMap returns the map, or a new empty one when a state stored before the
// resource existed left it nil.
func nonNilMap[V any](m map[string]V) map[string]V {
	if m == nil {
		return make(map[string]V)
	}

	return m
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (m *MemoryStorage) saveLocked() {
	if m.dataDir == "" {
		return
	}

	storage.ScheduleSave(m.dataDir, "ec2", m.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (m *MemoryStorage) Close() error {
	if m.dataDir == "" {
		return nil
	}

	if err := storage.Save(m.dataDir, "ec2", m); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// containsString checks if a slice contains a string.
func containsString(slice []string, s string) bool {
	for _, v := range slice {
		if v == s {
			return true
		}
	}

	return false
}
