package ec2

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"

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

// TerminateInstances terminates EC2 instances. Terminating a terminated
// instance succeeds and changes nothing. Termination or stop protection fails
// the request, but as AWS documents for termination protection, only the
// instances in the availability zones of the protected ones are spared; those
// in other zones are still terminated.
func (m *MemoryStorage) TerminateInstances(_ context.Context, instanceIDs []string) ([]InstanceStateChange, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	instances, err := m.instancesLocked(instanceIDs)
	if err != nil {
		return nil, err
	}

	refused := m.checkTerminableLocked(instanceIDs)
	protectedZones := m.protectedZonesLocked(instances)

	var changes []InstanceStateChange

	for _, inst := range instances {
		if !protectedZones[m.instanceZoneLocked(inst)] {
			changes = append(changes, m.terminateLocked(inst))
		}
	}

	m.saveLocked()

	if refused != nil {
		return nil, refused
	}

	return changes, nil
}

// DescribeInstances describes EC2 instances.
func (m *MemoryStorage) DescribeInstances(_ context.Context, instanceIDs []string) ([]*Reservation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(instanceIDs) == 0 {
		reservations := make([]*Reservation, 0, len(m.Reservations))

		for _, r := range m.Reservations {
			view := r.clone()
			for i, inst := range view.Instances {
				view.Instances[i] = m.instanceViewLocked(inst)
				view.Instances[i].LaunchIndex = i
			}

			reservations = append(reservations, view)
		}

		return reservations, nil
	}

	if err := m.checkInstancesExistLocked(instanceIDs); err != nil {
		return nil, err
	}

	reservationMap := make(map[string]*Reservation)

	for _, id := range instanceIDs {
		instance := m.Instances[id]

		for resID, res := range m.Reservations {
			for i, inst := range res.Instances {
				if inst.InstanceID == id {
					if _, ok := reservationMap[resID]; !ok {
						reservationMap[resID] = &Reservation{
							ReservationID: res.ReservationID,
							OwnerID:       res.OwnerID,
							Instances:     []*Instance{},
						}
					}

					view := m.instanceViewLocked(instance)
					view.LaunchIndex = i
					reservationMap[resID].Instances = append(reservationMap[resID].Instances, view)
				}
			}
		}
	}

	reservations := make([]*Reservation, 0, len(reservationMap))
	for _, r := range reservationMap {
		reservations = append(reservations, r)
	}

	return reservations, nil
}

// StartInstances starts stopped EC2 instances, assigning a new public IPv4
// address to those configured to receive one. Starting a running instance
// changes nothing; a stopping or terminated one is refused.
func (m *MemoryStorage) StartInstances(_ context.Context, instanceIDs []string) ([]InstanceStateChange, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	instances, err := m.instancesLocked(instanceIDs)
	if err != nil {
		return nil, err
	}

	if err := requireStates(instances, "started",
		InstanceStatePending, InstanceStateRunning, InstanceStateStopped); err != nil {
		return nil, err
	}

	var changes []InstanceStateChange

	for _, inst := range instances {
		change := changeState(inst,
			InstanceState{Code: InstanceStatePending, Name: InstanceStateNamePending},
			InstanceState{Code: InstanceStateRunning, Name: InstanceStateNameRunning})
		if change.PreviousState.Code == InstanceStateStopped {
			m.renewAutoPublicIPLocked(inst)
		}

		changes = append(changes, change)
	}

	m.saveLocked()

	return changes, nil
}

// StopInstances stops running EC2 instances, releasing the public IPv4
// addresses EC2 assigned them. Stopping a stopped instance changes nothing; a
// terminated one is refused.
func (m *MemoryStorage) StopInstances(_ context.Context, instanceIDs []string) ([]InstanceStateChange, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	instances, err := m.instancesLocked(instanceIDs)
	if err != nil {
		return nil, err
	}

	if err := requireStates(instances, "stopped",
		InstanceStatePending, InstanceStateRunning, InstanceStateStopping, InstanceStateStopped); err != nil {
		return nil, err
	}

	if err := m.checkNotProtectedLocked(instanceIDs, func(i *Instance) bool { return i.DisableAPIStop },
		"stopped", attrDisableAPIStop); err != nil {
		return nil, err
	}

	var changes []InstanceStateChange

	for _, inst := range instances {
		change := changeState(inst,
			InstanceState{Code: InstanceStateStopping, Name: InstanceStateNameStopping},
			InstanceState{Code: InstanceStateStopped, Name: InstanceStateNameStopped})
		if change.PreviousState != change.CurrentState {
			m.releaseAutoPublicIPLocked(inst)
		}

		changes = append(changes, change)
	}

	m.saveLocked()

	return changes, nil
}

// CreateSecurityGroup creates a new security group.
func (m *MemoryStorage) CreateSecurityGroup(_ context.Context, req *CreateSecurityGroupRequest) (*SecurityGroup, error) {
	// Group names are case-insensitive, so no spelling of the reserved name
	// can be taken.
	if strings.EqualFold(req.GroupName, DefaultSecurityGroupName) {
		return nil, &Error{
			Code:    errCodeInvalidGroupReserved,
			Message: fmt.Sprintf("The security group '%s' is reserved", DefaultSecurityGroupName),
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	scope := m.vpcScopeLocked(req.VpcID)

	// AWS compares the names within a VPC without case.
	for _, sg := range m.SecurityGroups {
		if strings.EqualFold(sg.GroupName, req.GroupName) && m.vpcScopeLocked(sg.VpcID) == scope {
			return nil, securityGroupDuplicate(req.GroupName, req.VpcID)
		}
	}

	sg := &SecurityGroup{
		GroupID:      securityGroupIDPrefix + generateID(),
		GroupName:    req.GroupName,
		Description:  req.GroupDescription,
		VpcID:        req.VpcID,
		IngressRules: []IPPermission{},
		EgressRules:  []IPPermission{defaultEgressPermission()},
	}

	m.SecurityGroups[sg.GroupID] = sg

	m.saveLocked()

	return sg.clone(), nil
}

// DeleteSecurityGroup deletes a security group. The default group of a VPC
// cannot be deleted, nor can a group that is in use.
func (m *MemoryStorage) DeleteSecurityGroup(_ context.Context, groupID, groupName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	sg := m.findSecurityGroup(groupID, groupName)
	if sg == nil {
		return securityGroupNotFound(groupID, groupName)
	}

	if m.isDefaultSecurityGroupLocked(sg) {
		return cannotDeleteDefaultSecurityGroup(sg.GroupID)
	}

	if err := m.checkSecurityGroupUnusedLocked(sg); err != nil {
		return err
	}

	delete(m.SecurityGroups, sg.GroupID)

	m.saveLocked()

	return nil
}

// AuthorizeSecurityGroupIngress adds ingress rules to a security group.
func (m *MemoryStorage) AuthorizeSecurityGroupIngress(ctx context.Context, groupID, groupName string, permissions []IPPermission) error {
	_, err := m.AuthorizeSecurityGroupRules(ctx, groupID, groupName, false, permissions, nil)

	return err
}

// AuthorizeSecurityGroupEgress adds egress rules to a security group.
func (m *MemoryStorage) AuthorizeSecurityGroupEgress(ctx context.Context, groupID string, permissions []IPPermission) error {
	_, err := m.AuthorizeSecurityGroupRules(ctx, groupID, "", true, permissions, nil)

	return err
}

// RevokeSecurityGroupIngress removes the sources of the permissions from the
// matching ingress rules. Match key is (IPProtocol, FromPort, ToPort) plus the
// source: within a matching rule, only the specified sources are removed (per
// AWS semantics). A rule left with no source is dropped entirely. A source that
// matches no rule fails with InvalidPermission.NotFound outside the default
// VPC; see RevokeSecurityGroupRulesDetailed.
func (m *MemoryStorage) RevokeSecurityGroupIngress(ctx context.Context, groupID, groupName string, permissions []IPPermission) error {
	_, err := m.RevokeSecurityGroupRules(ctx, groupID, groupName, false, permissions, nil)

	return err
}

// RevokeSecurityGroupEgress is the egress mirror of the ingress
// revoke. Egress lookup is by GroupID only, matching Authorize.
func (m *MemoryStorage) RevokeSecurityGroupEgress(ctx context.Context, groupID string, permissions []IPPermission) error {
	_, err := m.RevokeSecurityGroupRules(ctx, groupID, "", true, permissions, nil)

	return err
}

// DescribeSecurityGroups returns SGs filtered by GroupId / GroupName,
// or every SG when both filters are empty. A GroupName names a group of the
// default VPC only, as the AWS API does; callers look up a group of another
// VPC by ID or by the group-name filter. An ID or a name of no group is an
// InvalidGroup.NotFound error. The groups are deep copies, so the caller may
// read them while rules are authorized or revoked.
func (m *MemoryStorage) DescribeSecurityGroups(_ context.Context, groupIDs, groupNames []string) ([]*SecurityGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(groupIDs) == 0 && len(groupNames) == 0 {
		out := make([]*SecurityGroup, 0, len(m.SecurityGroups))
		for _, sg := range m.SecurityGroups {
			out = append(out, sg.clone())
		}

		return out, nil
	}

	out := make([]*SecurityGroup, 0)

	for _, id := range groupIDs {
		sg, ok := m.SecurityGroups[id]
		if !ok {
			return nil, securityGroupNotFound(id, "")
		}

		out = append(out, sg.clone())
	}

	for _, name := range groupNames {
		sg := m.findSecurityGroup("", name)
		if sg == nil {
			return nil, securityGroupNotFound("", name)
		}

		out = append(out, sg.clone())
	}

	return out, nil
}

// CreateKeyPair creates a new key pair.
func (m *MemoryStorage) CreateKeyPair(_ context.Context, keyName, _ string) (*KeyPair, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, kp := range m.KeyPairs {
		if kp.KeyName == keyName {
			return nil, &Error{
				Code:    "InvalidKeyPair.Duplicate",
				Message: fmt.Sprintf("The keypair '%s' already exists", keyName),
			}
		}
	}

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, &Error{
			Code:    "InternalError",
			Message: "Failed to generate key pair",
		}
	}

	pubKey, err := ssh.NewPublicKey(&privateKey.PublicKey)
	if err != nil {
		return nil, &Error{
			Code:    "InternalError",
			Message: "Failed to generate public key",
		}
	}

	fingerprint := generateFingerprint(pubKey.Marshal())

	privateKeyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(privateKey),
	})

	kp := &KeyPair{
		KeyName:        keyName,
		KeyFingerprint: fingerprint,
		KeyPairID:      "key-" + generateID(),
		KeyMaterial:    string(privateKeyPEM),
		CreateTime:     time.Now(),
		KeyType:        keyTypeRSA,
		PublicKey:      openSSHLine(pubKey, keyName),
	}

	m.KeyPairs[kp.KeyPairID] = kp

	m.saveLocked()

	return kp.clone(), nil
}

// DeleteKeyPair deletes a key pair.
func (m *MemoryStorage) DeleteKeyPair(_ context.Context, keyName, keyPairID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if keyPairID != "" {
		if _, exists := m.KeyPairs[keyPairID]; !exists {
			return &Error{
				Code:    errCodeInvalidKeyPairNotFound,
				Message: fmt.Sprintf("The key pair '%s' does not exist", keyPairID),
			}
		}

		delete(m.KeyPairs, keyPairID)

		m.saveLocked()

		return nil
	}

	for id, kp := range m.KeyPairs {
		if kp.KeyName == keyName {
			delete(m.KeyPairs, id)

			m.saveLocked()

			return nil
		}
	}

	return &Error{
		Code:    errCodeInvalidKeyPairNotFound,
		Message: fmt.Sprintf("The key pair '%s' does not exist", keyName),
	}
}

// DescribeKeyPairs describes key pairs.
func (m *MemoryStorage) DescribeKeyPairs(_ context.Context, keyNames, keyPairIDs []string) ([]*KeyPair, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(keyNames) == 0 && len(keyPairIDs) == 0 {
		return m.listAllKeyPairs(), nil
	}

	keyPairSet, err := m.collectKeyPairs(keyNames, keyPairIDs)
	if err != nil {
		return nil, err
	}

	return m.keyPairSetToSlice(keyPairSet), nil
}

// listAllKeyPairs returns all key pairs without KeyMaterial.
func (m *MemoryStorage) listAllKeyPairs() []*KeyPair {
	keyPairs := make([]*KeyPair, 0, len(m.KeyPairs))

	for _, kp := range m.KeyPairs {
		keyPairs = append(keyPairs, copyKeyPairInfo(kp))
	}

	return keyPairs
}

// collectKeyPairs collects key pairs by names and IDs.
func (m *MemoryStorage) collectKeyPairs(keyNames, keyPairIDs []string) (map[string]*KeyPair, error) {
	keyPairSet := make(map[string]*KeyPair)

	for _, name := range keyNames {
		kp, err := m.findKeyPairByName(name)
		if err != nil {
			return nil, err
		}

		keyPairSet[kp.KeyPairID] = kp
	}

	for _, id := range keyPairIDs {
		kp, exists := m.KeyPairs[id]
		if !exists {
			return nil, &Error{
				Code:    errCodeInvalidKeyPairNotFound,
				Message: fmt.Sprintf("The key pair '%s' does not exist", id),
			}
		}

		keyPairSet[kp.KeyPairID] = kp
	}

	return keyPairSet, nil
}

// findKeyPairByName finds a key pair by name.
func (m *MemoryStorage) findKeyPairByName(name string) (*KeyPair, error) {
	for _, kp := range m.KeyPairs {
		if kp.KeyName == name {
			return kp, nil
		}
	}

	return nil, &Error{
		Code:    errCodeInvalidKeyPairNotFound,
		Message: fmt.Sprintf("The key pair '%s' does not exist", name),
	}
}

// keyPairSetToSlice converts a key pair set to a slice without KeyMaterial.
func (m *MemoryStorage) keyPairSetToSlice(keyPairSet map[string]*KeyPair) []*KeyPair {
	keyPairs := make([]*KeyPair, 0, len(keyPairSet))

	for _, kp := range keyPairSet {
		keyPairs = append(keyPairs, copyKeyPairInfo(kp))
	}

	return keyPairs
}

// copyKeyPairInfo copies key pair info without KeyMaterial.
func copyKeyPairInfo(kp *KeyPair) *KeyPair {
	return &KeyPair{
		KeyName:        kp.KeyName,
		KeyFingerprint: kp.KeyFingerprint,
		KeyPairID:      kp.KeyPairID,
		CreateTime:     kp.CreateTime,
		KeyType:        kp.KeyType,
		PublicKey:      kp.PublicKey,
		Tags:           slices.Clone(kp.Tags),
	}
}

// findSecurityGroup finds a security group by ID or by name. A name is unique
// only within a VPC, so it names a group of the default VPC, the only VPC in
// which the AWS API accepts a group name. The caller must hold the lock.
func (m *MemoryStorage) findSecurityGroup(groupID, groupName string) *SecurityGroup {
	if groupID != "" {
		return m.SecurityGroups[groupID]
	}

	return m.securityGroupByNameLocked(groupName, m.inDefaultVPCLocked)
}

// securityGroupByNameLocked returns the group of the name among those that
// inScope accepts, ignoring case as AWS does. A stored state may hold names
// that differ only in case, so an exact match comes first and the lowest ID
// breaks the other ties. The caller must hold the lock.
func (m *MemoryStorage) securityGroupByNameLocked(name string, inScope func(*SecurityGroup) bool) *SecurityGroup {
	var found *SecurityGroup

	for _, sg := range m.SecurityGroups {
		if !strings.EqualFold(sg.GroupName, name) || !inScope(sg) {
			continue
		}

		if sg.GroupName == name {
			return sg
		}

		if found == nil || sg.GroupID < found.GroupID {
			found = sg
		}
	}

	return found
}

// vpcScopeLocked returns the key that group names are unique within for a group
// created in vpcID. A group without a VPC ID lives in the default VPC, so it
// shares the scope of a group that names the default VPC by its ID. The caller
// must hold the lock.
func (m *MemoryStorage) vpcScopeLocked(vpcID string) string {
	if vpcID != "" {
		return vpcID
	}

	for id, vpc := range m.Vpcs {
		if vpc.IsDefault {
			return id
		}
	}

	return ""
}

// securityGroupDuplicate is the InvalidGroup.Duplicate error of a group name
// already taken within its VPC.
func securityGroupDuplicate(groupName, vpcID string) error {
	msg := fmt.Sprintf("The security group '%s' already exists", groupName)
	if vpcID != "" {
		msg += fmt.Sprintf(" for VPC '%s'", vpcID)
	}

	return &Error{Code: errCodeInvalidGroupDuplicate, Message: msg}
}

// resolveSecurityGroups resolves security group IDs and names to
// GroupIdentifiers. A name names a group of the default VPC. The caller must
// hold the lock.
func (m *MemoryStorage) resolveSecurityGroups(groupIDs, groupNames []string) []GroupIdentifier {
	var result []GroupIdentifier

	for _, id := range groupIDs {
		if sg, exists := m.SecurityGroups[id]; exists {
			result = append(result, GroupIdentifier{
				GroupID:   sg.GroupID,
				GroupName: sg.GroupName,
			})
		}
	}

	for _, name := range groupNames {
		if sg := m.findSecurityGroup("", name); sg != nil {
			result = append(result, GroupIdentifier{
				GroupID:   sg.GroupID,
				GroupName: sg.GroupName,
			})
		}
	}

	return result
}

// generateID generates a random ID.
func generateID() string {
	return uuid.New().String()[:17]
}

// generatePrivateIP generates a random private IP address.
func generatePrivateIP() string {
	return fmt.Sprintf("10.0.%d.%d", randByte(), randByte())
}

// randByte returns a random byte value.
func randByte() int {
	b := make([]byte, 1)
	_, _ = rand.Read(b)

	return int(b[0])
}

// generateFingerprint generates a fingerprint from a public key.
func generateFingerprint(pubKey []byte) string {
	hash := sha256.Sum256(pubKey)

	return hex.EncodeToString(hash[:])
}

// CreateVpc creates a new VPC. It drops the host bits of the CIDR block, and
// refuses a block that is not IPv4 or whose netmask is outside /16 to /28.
func (m *MemoryStorage) CreateVpc(_ context.Context, req *CreateVpcRequest) (*Vpc, error) {
	block, err := canonicalBlock(req.CidrBlock, errCodeInvalidVpcRange)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	vpc := &Vpc{
		VpcID:              "vpc-" + generateID(),
		CidrBlock:          block.String(),
		State:              stateAvailable,
		IsDefault:          false,
		InstanceTenancy:    req.InstanceTenancy,
		EnableDNSSupport:   true, // matches AWS default
		EnableDNSHostnames: false,
		Tags:               []Tag{},
	}

	if vpc.InstanceTenancy == "" {
		vpc.InstanceTenancy = "default"
	}

	vpc.CidrBlockAssociations = []VpcCidrBlockAssociation{{
		AssociationID: newResourceID(vpcAssociationIDPrefix),
		CidrBlock:     vpc.CidrBlock,
		State:         cidrBlockAssociated,
	}}

	m.Vpcs[vpc.VpcID] = vpc

	main := newMainRouteTable(vpc, "rtb-"+generateID(), routeTableAssociationIDPrefix+generateID())
	m.RouteTables[main.RouteTableID] = main

	acl := newNetworkACL(vpc.VpcID, newResourceID(networkACLIDPrefix), true)
	m.NetworkACLs[acl.NetworkACLID] = acl

	m.addDefaultSecurityGroupLocked(vpc.VpcID, securityGroupIDPrefix+generateID())
	m.ensureRuleIDsLocked()

	m.saveLocked()

	return vpc.clone(), nil
}

// DeleteVpc deletes a VPC.
func (m *MemoryStorage) DeleteVpc(_ context.Context, vpcID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.Vpcs[vpcID]; !exists {
		return &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", vpcID),
		}
	}

	// Check for dependencies
	for _, subnet := range m.Subnets {
		if subnet.VpcID == vpcID {
			return vpcDependencyViolation()
		}
	}

	for _, igw := range m.InternetGateways {
		for _, attachment := range igw.Attachments {
			if attachment.VpcID == vpcID {
				return vpcDependencyViolation()
			}
		}
	}

	if err := m.checkNoEgressOnlyGatewaysLocked(vpcID); err != nil {
		return err
	}

	if err := m.checkNoRouteTablesLocked(vpcID); err != nil {
		return err
	}

	if err := m.checkNoSecurityGroupsLocked(vpcID); err != nil {
		return err
	}

	if err := m.checkNoNetworkACLsLocked(vpcID); err != nil {
		return err
	}

	if err := m.checkNoVpcEndpointsLocked(vpcID); err != nil {
		return err
	}

	if sg := m.defaultSecurityGroupLocked(vpcID); sg != nil {
		delete(m.SecurityGroups, sg.GroupID)
	}

	if acl := m.defaultNetworkACLLocked(vpcID); acl != nil {
		delete(m.NetworkACLs, acl.NetworkACLID)
	}

	delete(m.Vpcs, vpcID)
	m.deleteMainRouteTableLocked(vpcID)

	m.saveLocked()

	return nil
}

// DescribeVpcs describes VPCs.
func (m *MemoryStorage) DescribeVpcs(_ context.Context, vpcIDs []string) ([]*Vpc, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(vpcIDs) == 0 {
		vpcs := make([]*Vpc, 0, len(m.Vpcs))
		for _, vpc := range m.Vpcs {
			vpcs = append(vpcs, vpc.clone())
		}

		return vpcs, nil
	}

	vpcs := make([]*Vpc, 0, len(vpcIDs))

	for _, id := range vpcIDs {
		vpc, exists := m.Vpcs[id]
		if !exists {
			return nil, &Error{
				Code:    errCodeInvalidVpcIDNotFound,
				Message: fmt.Sprintf("The vpc ID '%s' does not exist", id),
			}
		}

		vpcs = append(vpcs, vpc.clone())
	}

	return vpcs, nil
}

// CreateSubnet creates a new subnet. It treats the CIDR block as CreateVpc
// does, and also refuses one outside the VPC's block or overlapping another
// subnet of the VPC.
func (m *MemoryStorage) CreateSubnet(_ context.Context, req *CreateSubnetRequest) (*Subnet, error) {
	block, err := canonicalBlock(req.CidrBlock, errCodeInvalidSubnetRange)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	vpc, exists := m.Vpcs[req.VpcID]
	if !exists {
		return nil, &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", req.VpcID),
		}
	}

	if err := m.checkSubnetBlockLocked(vpc, block); err != nil {
		return nil, err
	}

	subnet := &Subnet{
		SubnetID:                "subnet-" + generateID(),
		VpcID:                   req.VpcID,
		CidrBlock:               block.String(),
		AvailabilityZone:        req.AvailabilityZone,
		AvailableIPAddressCount: hostAddresses(block),
		State:                   stateAvailable,
		MapPublicIPOnLaunch:     false,
		Tags:                    []Tag{},
	}

	if subnet.AvailabilityZone == "" {
		subnet.AvailabilityZone = defaultZoneName(m.region)
	}

	m.Subnets[subnet.SubnetID] = subnet
	m.associateDefaultNetworkACLLocked(subnet, newResourceID(networkACLAssociationIDPrefix))

	m.saveLocked()

	return subnet.clone(), nil
}

// DeleteSubnet deletes a subnet that nothing is in.
func (m *MemoryStorage) DeleteSubnet(_ context.Context, subnetID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.Subnets[subnetID]; !exists {
		return &Error{
			Code:    errCodeInvalidSubnetIDNotFound,
			Message: fmt.Sprintf("The subnet ID '%s' does not exist", subnetID),
		}
	}

	if err := m.checkSubnetUnusedLocked(subnetID); err != nil {
		return err
	}

	delete(m.Subnets, subnetID)
	m.removeSubnetAssociationsLocked(subnetID)
	m.removeSubnetNetworkACLLocked(subnetID)

	m.saveLocked()

	return nil
}

// DescribeSubnets describes subnets.
func (m *MemoryStorage) DescribeSubnets(_ context.Context, subnetIDs []string) ([]*Subnet, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(subnetIDs) == 0 {
		subnets := make([]*Subnet, 0, len(m.Subnets))
		for _, subnet := range m.Subnets {
			subnets = append(subnets, subnet.clone())
		}

		return subnets, nil
	}

	subnets := make([]*Subnet, 0, len(subnetIDs))

	for _, id := range subnetIDs {
		subnet, exists := m.Subnets[id]
		if !exists {
			return nil, &Error{
				Code:    errCodeInvalidSubnetIDNotFound,
				Message: fmt.Sprintf("The subnet ID '%s' does not exist", id),
			}
		}

		subnets = append(subnets, subnet.clone())
	}

	return subnets, nil
}

// CreateInternetGateway creates a new internet gateway.
func (m *MemoryStorage) CreateInternetGateway(_ context.Context, _ *CreateInternetGatewayRequest) (*InternetGateway, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	igw := &InternetGateway{
		InternetGatewayID: "igw-" + generateID(),
		Attachments:       []InternetGatewayAttachment{},
		Tags:              []Tag{},
	}

	m.InternetGateways[igw.InternetGatewayID] = igw

	m.saveLocked()

	return igw.clone(), nil
}

// AttachInternetGateway attaches an internet gateway to a VPC.
func (m *MemoryStorage) AttachInternetGateway(_ context.Context, igwID, vpcID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	igw, exists := m.InternetGateways[igwID]
	if !exists {
		return &Error{
			Code:    errCodeInvalidInternetGatewayIDNotFound,
			Message: fmt.Sprintf("The internetGateway ID '%s' does not exist", igwID),
		}
	}

	if _, exists := m.Vpcs[vpcID]; !exists {
		return &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", vpcID),
		}
	}

	// A gateway is attached to one VPC at most, and a VPC has one gateway.
	if len(igw.Attachments) > 0 {
		return &Error{
			Code:    errCodeResourceAlreadyAssociated,
			Message: fmt.Sprintf("resource %s is already attached to network %s", igwID, igw.Attachments[0].VpcID),
		}
	}

	if m.vpcHasInternetGatewayLocked(vpcID) {
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Network %s already has an internet gateway attached", vpcID),
		}
	}

	igw.Attachments = append(igw.Attachments, InternetGatewayAttachment{
		VpcID: vpcID,
		State: stateAvailable,
	})

	m.saveLocked()

	return nil
}

// vpcHasInternetGatewayLocked reports whether an internet gateway is attached
// to the VPC.
func (m *MemoryStorage) vpcHasInternetGatewayLocked(vpcID string) bool {
	for _, igw := range m.InternetGateways {
		for _, attachment := range igw.Attachments {
			if attachment.VpcID == vpcID {
				return true
			}
		}
	}

	return false
}

// DetachInternetGateway detaches an internet gateway from a VPC.
func (m *MemoryStorage) DetachInternetGateway(_ context.Context, igwID, vpcID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	igw, exists := m.InternetGateways[igwID]
	if !exists {
		return &Error{
			Code:    errCodeInvalidInternetGatewayIDNotFound,
			Message: fmt.Sprintf("The internetGateway ID '%s' does not exist", igwID),
		}
	}

	for i, attachment := range igw.Attachments {
		if attachment.VpcID == vpcID {
			igw.Attachments = append(igw.Attachments[:i], igw.Attachments[i+1:]...)

			m.saveLocked()

			return nil
		}
	}

	return &Error{
		Code:    "Gateway.NotAttached",
		Message: fmt.Sprintf("Internet gateway '%s' is not attached to vpc '%s'", igwID, vpcID),
	}
}

// DeleteInternetGateway deletes an internet gateway.
func (m *MemoryStorage) DeleteInternetGateway(_ context.Context, igwID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	igw, exists := m.InternetGateways[igwID]
	if !exists {
		return &Error{
			Code:    errCodeInvalidInternetGatewayIDNotFound,
			Message: fmt.Sprintf("The internetGateway ID '%s' does not exist", igwID),
		}
	}

	if len(igw.Attachments) > 0 {
		return &Error{
			Code:    errCodeDependencyViolation,
			Message: fmt.Sprintf("Internet gateway '%s' has attachments and cannot be deleted", igwID),
		}
	}

	delete(m.InternetGateways, igwID)
	m.DeletedRouteTargets[igwID] = true

	m.saveLocked()

	return nil
}

// DescribeInternetGateways describes internet gateways.
func (m *MemoryStorage) DescribeInternetGateways(_ context.Context, igwIDs []string) ([]*InternetGateway, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(igwIDs) == 0 {
		igws := make([]*InternetGateway, 0, len(m.InternetGateways))
		for _, igw := range m.InternetGateways {
			igws = append(igws, igw.clone())
		}

		return igws, nil
	}

	igws := make([]*InternetGateway, 0, len(igwIDs))

	for _, id := range igwIDs {
		igw, exists := m.InternetGateways[id]
		if !exists {
			return nil, &Error{
				Code:    errCodeInvalidInternetGatewayIDNotFound,
				Message: fmt.Sprintf("The internetGateway ID '%s' does not exist", id),
			}
		}

		igws = append(igws, igw.clone())
	}

	return igws, nil
}

// CreateRouteTable creates a new route table.
func (m *MemoryStorage) CreateRouteTable(_ context.Context, req *CreateRouteTableRequest) (*RouteTable, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	vpc, exists := m.Vpcs[req.VpcID]
	if !exists {
		return nil, &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", req.VpcID),
		}
	}

	rt := &RouteTable{
		RouteTableID: "rtb-" + generateID(),
		VpcID:        req.VpcID,
		Routes:       localRoutes(vpc),
		Associations: []RouteTableAssociation{},
		Tags:         []Tag{},
	}

	m.RouteTables[rt.RouteTableID] = rt

	m.saveLocked()

	return rt.clone(), nil
}

// CreateRoute creates a route in a route table.
func (m *MemoryStorage) CreateRoute(_ context.Context, req *CreateRouteRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rt, exists := m.RouteTables[req.RouteTableID]
	if !exists {
		return &Error{
			Code:    errCodeInvalidRouteTableIDNotFound,
			Message: fmt.Sprintf("The routeTable ID '%s' does not exist", req.RouteTableID),
		}
	}

	// Before the duplicate check: Terraform tells by this error that the local
	// route cannot be created.
	if req.target().GatewayID == localGatewayID {
		return errLocalGatewayNotFound()
	}

	route := Route{
		DestinationCidrBlock:     req.DestinationCidrBlock,
		DestinationIPv6CidrBlock: req.DestinationIPv6CidrBlock,
		DestinationPrefixListID:  req.DestinationPrefixListID,
		RouteTarget:              req.target(),
		State:                    routeStateActive,
		Origin:                   routeOriginCreateRoute,
	}

	if err := checkPrefixListTarget(route.DestinationPrefixListID, &route.RouteTarget); err != nil {
		return err
	}

	if slices.ContainsFunc(rt.Routes, func(r Route) bool { return r.leadsTo(route.destination()) }) {
		return &Error{
			Code:    errCodeRouteAlreadyExists,
			Message: "The route already exists",
		}
	}

	rt.Routes = append(rt.Routes, route)

	m.saveLocked()

	return nil
}

// AssociateRouteTable associates a route table with a subnet.
func (m *MemoryStorage) AssociateRouteTable(_ context.Context, req *AssociateRouteTableRequest) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rt, exists := m.RouteTables[req.RouteTableID]
	if !exists {
		return "", &Error{
			Code:    errCodeInvalidRouteTableIDNotFound,
			Message: fmt.Sprintf("The routeTable ID '%s' does not exist", req.RouteTableID),
		}
	}

	if err := m.checkAssociableLocked(rt, req.SubnetID); err != nil {
		return "", err
	}

	associationID := routeTableAssociationIDPrefix + generateID()
	rt.Associations = append(rt.Associations, RouteTableAssociation{
		RouteTableAssociationID: associationID,
		RouteTableID:            req.RouteTableID,
		SubnetID:                req.SubnetID,
		Main:                    false,
	})

	m.saveLocked()

	return associationID, nil
}

// DescribeRouteTables describes route tables.
func (m *MemoryStorage) DescribeRouteTables(_ context.Context, rtbIDs []string) ([]*RouteTable, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(rtbIDs) == 0 {
		rts := make([]*RouteTable, 0, len(m.RouteTables))
		for _, rt := range m.RouteTables {
			rts = append(rts, m.describedRouteTableLocked(rt))
		}

		return rts, nil
	}

	rts := make([]*RouteTable, 0, len(rtbIDs))

	for _, id := range rtbIDs {
		rt, exists := m.RouteTables[id]
		if !exists {
			return nil, &Error{
				Code:    errCodeInvalidRouteTableIDNotFound,
				Message: fmt.Sprintf("The routeTable ID '%s' does not exist", id),
			}
		}

		rts = append(rts, m.describedRouteTableLocked(rt))
	}

	return rts, nil
}

// CreateNatGateway creates a new NAT gateway.
func (m *MemoryStorage) CreateNatGateway(_ context.Context, req *CreateNatGatewayRequest) (*NatGateway, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	subnet, exists := m.Subnets[req.SubnetID]
	if !exists {
		return nil, &Error{
			Code:    errCodeInvalidSubnetIDNotFound,
			Message: fmt.Sprintf("The subnet ID '%s' does not exist", req.SubnetID),
		}
	}

	natgw := &NatGateway{
		NatGatewayID: natGatewayIDPrefix + generateID(),
		SubnetID:     req.SubnetID,
		VpcID:        subnet.VpcID,
		State:        stateAvailable,
		Tags:         []Tag{},
	}

	// Before the Elastic IP address is claimed, which a refusal must not leave.
	address, err := m.subnetIPLocked(subnet, req.PrivateIPAddress)
	if err != nil {
		return nil, err
	}

	if req.ConnectivityType == connectivityTypePrivate {
		natgw.ConnectivityType = connectivityTypePrivate
	} else {
		natgw.ConnectivityType = "public"
		natgw.AllocationID = req.AllocationID

		if err := m.claimNatAddressLocked(req.AllocationID); err != nil {
			return nil, err
		}
	}

	m.NatGateways[natgw.NatGatewayID] = natgw
	m.addNatInterfaceLocked(natgw, subnet, newResourceID(networkInterfaceIDPrefix), address)

	m.saveLocked()

	return m.natGatewayViewLocked(natgw), nil
}

// DescribeNatGateways describes NAT gateways.
func (m *MemoryStorage) DescribeNatGateways(_ context.Context, natgwIDs []string) ([]*NatGateway, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(natgwIDs) == 0 {
		natgws := make([]*NatGateway, 0, len(m.NatGateways))
		for _, natgw := range m.NatGateways {
			natgws = append(natgws, m.natGatewayViewLocked(natgw))
		}

		return natgws, nil
	}

	natgws := make([]*NatGateway, 0, len(natgwIDs))

	for _, id := range natgwIDs {
		natgw, exists := m.NatGateways[id]
		if !exists {
			return nil, &Error{
				Code:    "NatGatewayNotFound",
				Message: fmt.Sprintf("The natGateway ID '%s' does not exist", id),
			}
		}

		natgws = append(natgws, m.natGatewayViewLocked(natgw))
	}

	return natgws, nil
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

// checkTaggedResourcesLocked refuses a list that names an unknown resource, so
// that a tag request changes all of its resources or none. The caller must hold
// the lock.
func (m *MemoryStorage) checkTaggedResourcesLocked(resourceIDs []string) error {
	for _, id := range resourceIDs {
		if _, _, err := m.lookupTagsLocked(id); err != nil {
			return err
		}
	}

	return nil
}

// CreateTags adds or overwrites tags on the listed resources.
func (m *MemoryStorage) CreateTags(_ context.Context, resourceIDs []string, tags []Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkTaggedResourcesLocked(resourceIDs); err != nil {
		return err
	}

	for _, id := range resourceIDs {
		current, _, err := m.lookupTagsLocked(id)
		if err != nil {
			return err
		}

		updated := mergeTags(current, tags)

		if err := m.setTagsLocked(id, updated); err != nil {
			return err
		}
	}

	m.saveLocked()

	return nil
}

// ModifyVpcAttribute applies VPC attribute updates. Only set (non-nil) fields
// are touched, matching the AWS one-attribute-per-call semantics.
func (m *MemoryStorage) ModifyVpcAttribute(_ context.Context, vpcID string, updates VpcAttributeUpdates) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	vpc, ok := m.Vpcs[vpcID]
	if !ok {
		return &Error{
			Code:    errCodeInvalidVpcIDNotFound,
			Message: fmt.Sprintf("The vpc ID '%s' does not exist", vpcID),
		}
	}

	if updates.EnableDNSHostnames != nil {
		vpc.EnableDNSHostnames = *updates.EnableDNSHostnames
	}

	if updates.EnableDNSSupport != nil {
		vpc.EnableDNSSupport = *updates.EnableDNSSupport
	}

	m.saveLocked()

	return nil
}

// ModifySubnetAttribute applies subnet attribute updates.
func (m *MemoryStorage) ModifySubnetAttribute(_ context.Context, subnetID string, updates SubnetAttributeUpdates) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	subnet, ok := m.Subnets[subnetID]
	if !ok {
		return &Error{
			Code:    errCodeInvalidSubnetIDNotFound,
			Message: fmt.Sprintf("The subnet ID '%s' does not exist", subnetID),
		}
	}

	if updates.MapPublicIPOnLaunch != nil {
		subnet.MapPublicIPOnLaunch = *updates.MapPublicIPOnLaunch
	}

	_ = updates.AssignIPv6AddressOnCreation // accepted but not modeled

	m.saveLocked()

	return nil
}

// DeleteTags removes the listed tags from the resources. An empty tag list
// removes all tags. A tag with AnyValue matches its key whatever the value.
func (m *MemoryStorage) DeleteTags(_ context.Context, resourceIDs []string, tags []Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkTaggedResourcesLocked(resourceIDs); err != nil {
		return err
	}

	for _, id := range resourceIDs {
		current, _, err := m.lookupTagsLocked(id)
		if err != nil {
			return err
		}

		var updated []Tag
		if len(tags) == 0 {
			updated = nil
		} else {
			updated = removeTags(current, tags)
		}

		if err := m.setTagsLocked(id, updated); err != nil {
			return err
		}
	}

	m.saveLocked()

	return nil
}

// DescribeTags returns all tags across all resources, optionally filtered by
// resource-id or key. Other filters are accepted for compatibility but ignored.
func (m *MemoryStorage) DescribeTags(_ context.Context, filters map[string][]string) ([]TagDescription, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	descriptions := make([]TagDescription, 0)

	for id, getTags := range m.tagSourcesLocked() {
		resourceType := resourceTypeForID(id)

		for _, t := range getTags() {
			descriptions = append(descriptions, TagDescription{
				ResourceID:   id,
				ResourceType: resourceType,
				Key:          t.Key,
				Value:        t.Value,
			})
		}
	}

	slices.SortFunc(descriptions, func(a, b TagDescription) int {
		return strings.Compare(tagDescriptionKey(a), tagDescriptionKey(b))
	})

	return tagDescriptionFilters.apply(descriptions, filters)
}

// lookupTagsLocked returns the current tags and a setter for the resource ID.
// The caller must hold the appropriate lock.
func (m *MemoryStorage) lookupTagsLocked(id string) ([]Tag, func([]Tag), error) {
	if vpc, ok := m.Vpcs[id]; ok {
		return vpc.Tags, func(t []Tag) { vpc.Tags = t }, nil
	}

	if subnet, ok := m.Subnets[id]; ok {
		return subnet.Tags, func(t []Tag) { subnet.Tags = t }, nil
	}

	if igw, ok := m.InternetGateways[id]; ok {
		return igw.Tags, func(t []Tag) { igw.Tags = t }, nil
	}

	if rt, ok := m.RouteTables[id]; ok {
		return rt.Tags, func(t []Tag) { rt.Tags = t }, nil
	}

	if natgw, ok := m.NatGateways[id]; ok {
		return natgw.Tags, func(t []Tag) { natgw.Tags = t }, nil
	}

	if inst, ok := m.Instances[id]; ok {
		return inst.Tags, func(t []Tag) { inst.Tags = t }, nil
	}

	if sg, ok := m.SecurityGroups[id]; ok {
		return sg.Tags, func(t []Tag) { sg.Tags = t }, nil
	}

	if strings.HasPrefix(id, securityGroupRuleIDPrefix) {
		if meta := m.ruleMetaLocked(id); meta != nil {
			return meta.Tags, func(t []Tag) { meta.Tags = t }, nil
		}
	}

	if kp, ok := m.KeyPairs[id]; ok {
		return kp.Tags, func(t []Tag) { kp.Tags = t }, nil
	}

	if addr, ok := m.Addresses[id]; ok {
		return addr.Tags, func(t []Tag) { addr.Tags = t }, nil
	}

	if eni, ok := m.NetworkInterfaces[id]; ok {
		return eni.Tags, func(t []Tag) { eni.Tags = t }, nil
	}

	return m.lookupLaterTagsLocked(id)
}

// lookupLaterTagsLocked is lookupTagsLocked for volumes, snapshots, launch
// templates, network ACLs and VPC endpoints. The caller must hold the
// appropriate lock.
func (m *MemoryStorage) lookupLaterTagsLocked(id string) ([]Tag, func([]Tag), error) {
	if acl, ok := m.NetworkACLs[id]; ok {
		return acl.Tags, func(t []Tag) { acl.Tags = t }, nil
	}

	if vol, ok := m.Volumes[id]; ok {
		return vol.Tags, func(t []Tag) { vol.Tags = t }, nil
	}

	if snap, ok := m.Snapshots[id]; ok {
		return snap.Tags, func(t []Tag) { snap.Tags = t }, nil
	}

	if lt, ok := m.LaunchTemplates[id]; ok {
		return lt.Tags, func(t []Tag) { lt.Tags = t }, nil
	}

	if endpoint, ok := m.VpcEndpoints[id]; ok {
		return endpoint.Tags, func(t []Tag) { endpoint.Tags = t }, nil
	}

	if gateway, ok := m.EgressOnlyInternetGateways[id]; ok {
		return gateway.Tags, func(t []Tag) { gateway.Tags = t }, nil
	}

	return nil, nil, &Error{
		Code:    "InvalidID",
		Message: fmt.Sprintf("The ID '%s' is not valid", id),
	}
}

func (m *MemoryStorage) setTagsLocked(id string, tags []Tag) error {
	_, set, err := m.lookupTagsLocked(id)
	if err != nil {
		return err
	}

	set(tags)

	return nil
}

// tagSourcesLocked returns a map of resource-id to a closure returning that
// resource's tag list. Used to iterate every taggable resource.
func (m *MemoryStorage) tagSourcesLocked() map[string]func() []Tag {
	out := make(map[string]func() []Tag)

	for id, v := range m.Vpcs {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.Subnets {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.InternetGateways {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.RouteTables {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.NatGateways {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.Instances {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.SecurityGroups {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.KeyPairs {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.Addresses {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.NetworkInterfaces {
		out[id] = func() []Tag { return v.Tags }
	}

	m.laterTagSourcesLocked(out)
	m.ruleTagSourcesLocked(out)

	return out
}

// laterTagSourcesLocked adds volumes, snapshots, launch templates, network
// ACLs, VPC endpoints and egress-only internet gateways to the tag sources. The
// caller must hold the lock.
func (m *MemoryStorage) laterTagSourcesLocked(out map[string]func() []Tag) {
	for id, v := range m.EgressOnlyInternetGateways {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.VpcEndpoints {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.NetworkACLs {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.Volumes {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.Snapshots {
		out[id] = func() []Tag { return v.Tags }
	}

	for id, v := range m.LaunchTemplates {
		out[id] = func() []Tag { return v.Tags }
	}
}

// Resource types that both TagSpecifications and tag descriptions name.
const (
	resourceTypeKeyPair    = "key-pair"
	resourceTypeNatGateway = "natgateway"
)

// resourceTypePrefixes maps EC2 resource ID prefixes to their resource-type
// strings. Order does not matter; longer-prefix matches are not required since
// EC2 prefixes do not collide.
var resourceTypePrefixes = map[string]string{
	"vpc-":    "vpc",
	"subnet-": "subnet",
	"igw-":    "internet-gateway",
	"rtb-":    "route-table",
	"i-":      "instance",
	"sg-":     "security-group",
	"sgr-":    resourceTypeSecurityGroupRule,
	"key-":    resourceTypeKeyPair,

	natGatewayIDPrefix:       resourceTypeNatGateway,
	allocationIDPrefix:       "elastic-ip",
	networkInterfaceIDPrefix: "network-interface",
	volumeIDPrefix:           "volume",
	snapshotIDPrefix:         "snapshot",
	launchTemplateIDPrefix:   resourceTypeLaunchTemplate,
	networkACLIDPrefix:       resourceTypeNetworkACL,
	vpcEndpointIDPrefix:      resourceTypeVpcEndpoint,

	egressOnlyInternetGatewayIDPrefix: resourceTypeEgressOnlyGateway,
}

// resourceTypeForID maps an EC2 resource ID prefix to its resource-type string.
func resourceTypeForID(id string) string {
	for prefix, rtype := range resourceTypePrefixes {
		if strings.HasPrefix(id, prefix) {
			return rtype
		}
	}

	return ""
}

// mergeTags upserts new tags into existing, replacing values for matching keys.
func mergeTags(existing, incoming []Tag) []Tag {
	merged := make([]Tag, 0, len(existing)+len(incoming))
	merged = append(merged, existing...)

	for _, t := range incoming {
		replaced := false

		for i, e := range merged {
			if e.Key == t.Key {
				merged[i].Value = t.Value
				replaced = true

				break
			}
		}

		if !replaced {
			merged = append(merged, t)
		}
	}

	return merged
}

// removeTags returns existing minus any matches in toRemove. A toRemove entry
// with AnyValue matches all values for that key.
func removeTags(existing, toRemove []Tag) []Tag {
	out := make([]Tag, 0, len(existing))

	for _, e := range existing {
		drop := false

		for _, r := range toRemove {
			if r.Key != e.Key {
				continue
			}

			if r.AnyValue || r.Value == e.Value {
				drop = true

				break
			}
		}

		if !drop {
			out = append(out, e)
		}
	}

	return out
}
