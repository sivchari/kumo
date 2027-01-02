package eks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// EpochTime is a custom type for serializing time.Time to Unix epoch seconds.
type EpochTime float64

// NewEpochTime creates an EpochTime from time.Time.
func NewEpochTime(t time.Time) EpochTime {
	return EpochTime(float64(t.UnixNano()) / 1e9)
}

// Cluster represents an EKS cluster.
type Cluster struct {
	Name                      string                     `json:"name"`
	Arn                       string                     `json:"arn"`
	CreatedAt                 *EpochTime                 `json:"createdAt,omitempty"`
	Version                   string                     `json:"version,omitempty"`
	Endpoint                  string                     `json:"endpoint,omitempty"`
	RoleArn                   string                     `json:"roleArn,omitempty"`
	ResourcesVpcConfig        *VpcConfigResponse         `json:"resourcesVpcConfig,omitempty"`
	KubernetesNetworkConfig   *KubernetesNetworkConfig   `json:"kubernetesNetworkConfig,omitempty"`
	Logging                   *Logging                   `json:"logging,omitempty"`
	Identity                  *Identity                  `json:"identity,omitempty"`
	Status                    string                     `json:"status"`
	CertificateAuthority      *Certificate               `json:"certificateAuthority,omitempty"`
	PlatformVersion           string                     `json:"platformVersion,omitempty"`
	Tags                      map[string]string          `json:"tags,omitempty"`
	EncryptionConfig          []EncryptionConfig         `json:"encryptionConfig,omitempty"`
	Health                    *ClusterHealth             `json:"health,omitempty"`
	OutpostConfig             *OutpostConfig             `json:"outpostConfig,omitempty"`
	AccessConfig              *AccessConfig              `json:"accessConfig,omitempty"`
	UpgradePolicy             *UpgradePolicy             `json:"upgradePolicy,omitempty"`
	ZonalShiftConfig          *ZonalShiftConfig          `json:"zonalShiftConfig,omitempty"`
	RemoteNetworkConfig       *RemoteNetworkConfig       `json:"remoteNetworkConfig,omitempty"`
	ComputeConfig             *ComputeConfig             `json:"computeConfig,omitempty"`
	StorageConfig             *StorageConfig             `json:"storageConfig,omitempty"`
	ControlPlaneScalingConfig *ControlPlaneScalingConfig `json:"controlPlaneScalingConfig,omitempty"`
	DeletionProtection        bool                       `json:"deletionProtection"`
	// The settings of the Kubernetes components are kept as they were sent:
	// kumo runs none of them.
	KubeAPIServerConfig         json.RawMessage `json:"kubeApiServerConfig,omitempty"`
	KubeControllerManagerConfig json.RawMessage `json:"kubeControllerManagerConfig,omitempty"`
	KubeSchedulerConfig         json.RawMessage `json:"kubeSchedulerConfig,omitempty"`

	// replayed marks the answer to a retried create.
	replayed bool
}

// VpcConfigRequest represents the VPC configuration for a cluster request.
type VpcConfigRequest struct {
	SubnetIDs              []string `json:"subnetIds,omitempty"`
	SecurityGroupIDs       []string `json:"securityGroupIds,omitempty"`
	EndpointPublicAccess   *bool    `json:"endpointPublicAccess,omitempty"`
	EndpointPrivateAccess  *bool    `json:"endpointPrivateAccess,omitempty"`
	PublicAccessCidrs      []string `json:"publicAccessCidrs,omitempty"`
	ControlPlaneEgressMode string   `json:"controlPlaneEgressMode,omitempty"`
}

// VpcConfigResponse represents the VPC configuration for a cluster response.
type VpcConfigResponse struct {
	SubnetIDs              []string `json:"subnetIds,omitempty"`
	SecurityGroupIDs       []string `json:"securityGroupIds,omitempty"`
	ClusterSecurityGroupID string   `json:"clusterSecurityGroupId,omitempty"`
	VpcID                  string   `json:"vpcId,omitempty"`
	EndpointPublicAccess   bool     `json:"endpointPublicAccess"`
	EndpointPrivateAccess  bool     `json:"endpointPrivateAccess"`
	PublicAccessCidrs      []string `json:"publicAccessCidrs,omitempty"`
	ControlPlaneEgressMode string   `json:"controlPlaneEgressMode,omitempty"`
}

// KubernetesNetworkConfig represents the Kubernetes network configuration.
type KubernetesNetworkConfig struct {
	ServiceIpv4Cidr      string          `json:"serviceIpv4Cidr,omitempty"`
	ServiceIpv6Cidr      string          `json:"serviceIpv6Cidr,omitempty"`
	IPFamily             string          `json:"ipFamily,omitempty"`
	ElasticLoadBalancing json.RawMessage `json:"elasticLoadBalancing,omitempty"`
}

// Logging represents the cluster logging configuration.
type Logging struct {
	ClusterLogging []LogSetup `json:"clusterLogging,omitempty"`
}

// LogSetup represents a log setup.
type LogSetup struct {
	Types   []string `json:"types,omitempty"`
	Enabled *bool    `json:"enabled,omitempty"`
}

// Identity represents the identity provider information.
type Identity struct {
	Oidc *OIDC `json:"oidc,omitempty"`
}

// OIDC represents the OIDC identity provider.
type OIDC struct {
	Issuer string `json:"issuer,omitempty"`
}

// Certificate represents the certificate authority data.
type Certificate struct {
	Data string `json:"data,omitempty"`
}

// EncryptionConfig represents the encryption configuration.
type EncryptionConfig struct {
	Resources []string  `json:"resources,omitempty"`
	Provider  *Provider `json:"provider,omitempty"`
}

// Provider represents the encryption provider.
type Provider struct {
	KeyArn string `json:"keyArn,omitempty"`
}

// ClusterHealth represents the cluster health status.
type ClusterHealth struct {
	Issues []Issue `json:"issues,omitempty"`
}

// OutpostConfig represents the outpost configuration.
type OutpostConfig struct {
	OutpostArns              []string               `json:"outpostArns,omitempty"`
	ControlPlaneInstanceType string                 `json:"controlPlaneInstanceType,omitempty"`
	ControlPlanePlacement    *ControlPlanePlacement `json:"controlPlanePlacement,omitempty"`
	EtcdInstanceType         string                 `json:"etcdInstanceType,omitempty"`
	EtcdPlacement            *EtcdPlacement         `json:"etcdPlacement,omitempty"`
}

// ControlPlanePlacement represents where Outposts control planes are placed.
type ControlPlanePlacement struct {
	GroupName   string `json:"groupName,omitempty"`
	SpreadLevel string `json:"spreadLevel,omitempty"`
}

// UnmarshalJSON also reads a bare string as the group name, which is how
// earlier snapshots hold the placement.
func (p *ControlPlanePlacement) UnmarshalJSON(data []byte) error {
	if bytes.HasPrefix(data, []byte(`"`)) {
		if err := json.Unmarshal(data, &p.GroupName); err != nil {
			return fmt.Errorf("failed to unmarshal the placement group name: %w", err)
		}

		return nil
	}

	type plain ControlPlanePlacement

	if err := json.Unmarshal(data, (*plain)(p)); err != nil {
		return fmt.Errorf("failed to unmarshal the placement: %w", err)
	}

	return nil
}

// EtcdPlacement represents where Outposts etcd instances are placed.
type EtcdPlacement struct {
	SpreadLevel string `json:"spreadLevel,omitempty"`
}

// AccessConfig represents the access configuration of a cluster.
type AccessConfig struct {
	BootstrapClusterCreatorAdminPermissions *bool  `json:"bootstrapClusterCreatorAdminPermissions,omitempty"`
	AuthenticationMode                      string `json:"authenticationMode,omitempty"`
}

// UpgradePolicy represents the upgrade policy of a cluster.
type UpgradePolicy struct {
	SupportType string `json:"supportType,omitempty"`
}

// ZonalShiftConfig represents the zonal shift configuration.
type ZonalShiftConfig struct {
	Enabled *bool `json:"enabled,omitempty"`
}

// RemoteNetworkConfig represents the networks of hybrid nodes.
type RemoteNetworkConfig struct {
	RemoteNodeNetworks []RemoteNetwork `json:"remoteNodeNetworks,omitempty"`
	RemotePodNetworks  []RemoteNetwork `json:"remotePodNetworks,omitempty"`
}

// RemoteNetwork represents one remote node or pod network.
type RemoteNetwork struct {
	Cidrs []string `json:"cidrs,omitempty"`
}

// ComputeConfig represents the compute configuration of EKS Auto Mode.
type ComputeConfig struct {
	Enabled     *bool    `json:"enabled,omitempty"`
	NodePools   []string `json:"nodePools,omitempty"`
	NodeRoleArn string   `json:"nodeRoleArn,omitempty"`
}

// StorageConfig represents the storage configuration of EKS Auto Mode.
type StorageConfig struct {
	BlockStorage *BlockStorage `json:"blockStorage,omitempty"`
}

// BlockStorage represents the block storage configuration.
type BlockStorage struct {
	Enabled *bool `json:"enabled,omitempty"`
}

// ControlPlaneScalingConfig represents the provisioned control plane tier.
type ControlPlaneScalingConfig struct {
	Tier string `json:"tier,omitempty"`
}

// Nodegroup represents an EKS node group.
type Nodegroup struct {
	NodegroupName    string              `json:"nodegroupName"`
	NodegroupArn     string              `json:"nodegroupArn"`
	ClusterName      string              `json:"clusterName"`
	Version          string              `json:"version,omitempty"`
	ReleaseVersion   string              `json:"releaseVersion,omitempty"`
	CreatedAt        *EpochTime          `json:"createdAt,omitempty"`
	ModifiedAt       *EpochTime          `json:"modifiedAt,omitempty"`
	Status           string              `json:"status"`
	CapacityType     string              `json:"capacityType,omitempty"`
	ScalingConfig    *NodegroupScaling   `json:"scalingConfig,omitempty"`
	InstanceTypes    []string            `json:"instanceTypes,omitempty"`
	Subnets          []string            `json:"subnets,omitempty"`
	RemoteAccess     *RemoteAccessConfig `json:"remoteAccess,omitempty"`
	AmiType          string              `json:"amiType,omitempty"`
	NodeRole         string              `json:"nodeRole,omitempty"`
	Labels           map[string]string   `json:"labels,omitempty"`
	Taints           []Taint             `json:"taints,omitempty"`
	Resources        *NodegroupResources `json:"resources,omitempty"`
	DiskSize         *int                `json:"diskSize,omitempty"`
	Health           *NodegroupHealth    `json:"health,omitempty"`
	UpdateConfig     *NodegroupUpdate    `json:"updateConfig,omitempty"`
	LaunchTemplate   *LaunchTemplate     `json:"launchTemplate,omitempty"`
	NodeRepairConfig *NodeRepairConfig   `json:"nodeRepairConfig,omitempty"`
	WarmPoolConfig   *WarmPoolConfig     `json:"warmPoolConfig,omitempty"`
	Tags             map[string]string   `json:"tags,omitempty"`

	// replayed marks the answer to a retried create.
	replayed bool
}

// NodegroupScaling represents the scaling configuration for a node group.
type NodegroupScaling struct {
	MinSize     *int `json:"minSize,omitempty"`
	MaxSize     *int `json:"maxSize,omitempty"`
	DesiredSize *int `json:"desiredSize,omitempty"`
}

// RemoteAccessConfig represents the remote access configuration.
type RemoteAccessConfig struct {
	Ec2SshKey            string   `json:"ec2SshKey,omitempty"`
	SourceSecurityGroups []string `json:"sourceSecurityGroups,omitempty"`
}

// Taint represents a Kubernetes taint.
type Taint struct {
	Key    string `json:"key,omitempty"`
	Value  string `json:"value,omitempty"`
	Effect string `json:"effect,omitempty"`
}

// NodegroupResources represents the resources associated with a node group.
type NodegroupResources struct {
	AutoScalingGroups         []AutoScalingGroup `json:"autoScalingGroups,omitempty"`
	RemoteAccessSecurityGroup string             `json:"remoteAccessSecurityGroup,omitempty"`
}

// AutoScalingGroup represents an auto scaling group.
type AutoScalingGroup struct {
	Name string `json:"name,omitempty"`
}

// NodegroupHealth represents the health status of a node group.
type NodegroupHealth struct {
	Issues []Issue `json:"issues,omitempty"`
}

// Issue represents a health issue of a cluster or node group.
type Issue struct {
	Code        string   `json:"code,omitempty"`
	Message     string   `json:"message,omitempty"`
	ResourceIDs []string `json:"resourceIds,omitempty"`
}

// NodegroupUpdate represents the update configuration for a node group.
type NodegroupUpdate struct {
	MaxUnavailable           *int   `json:"maxUnavailable,omitempty"`
	MaxUnavailablePercentage *int   `json:"maxUnavailablePercentage,omitempty"`
	UpdateStrategy           string `json:"updateStrategy,omitempty"`
}

// LaunchTemplate represents a launch template specification.
type LaunchTemplate struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
	ID      string `json:"id,omitempty"`
}

// NodeRepairConfig represents the node auto repair configuration.
type NodeRepairConfig struct {
	Enabled                             *bool                `json:"enabled,omitempty"`
	MaxParallelNodesRepairedCount       *int                 `json:"maxParallelNodesRepairedCount,omitempty"`
	MaxParallelNodesRepairedPercentage  *int                 `json:"maxParallelNodesRepairedPercentage,omitempty"`
	MaxUnhealthyNodeThresholdCount      *int                 `json:"maxUnhealthyNodeThresholdCount,omitempty"`
	MaxUnhealthyNodeThresholdPercentage *int                 `json:"maxUnhealthyNodeThresholdPercentage,omitempty"`
	NodeRepairConfigOverrides           []NodeRepairOverride `json:"nodeRepairConfigOverrides,omitempty"`
}

// NodeRepairOverride represents the repair rule of one node condition.
type NodeRepairOverride struct {
	MinRepairWaitTimeMins   *int   `json:"minRepairWaitTimeMins,omitempty"`
	NodeMonitoringCondition string `json:"nodeMonitoringCondition,omitempty"`
	NodeUnhealthyReason     string `json:"nodeUnhealthyReason,omitempty"`
	RepairAction            string `json:"repairAction,omitempty"`
}

// WarmPoolConfig represents the warm pool of a node group.
type WarmPoolConfig struct {
	Enabled                  *bool  `json:"enabled,omitempty"`
	MaxGroupPreparedCapacity *int   `json:"maxGroupPreparedCapacity,omitempty"`
	MinSize                  *int   `json:"minSize,omitempty"`
	PoolState                string `json:"poolState,omitempty"`
	ReuseOnScaleIn           *bool  `json:"reuseOnScaleIn,omitempty"`
}

// Request types.

// CreateClusterRequest represents a CreateCluster request.
type CreateClusterRequest struct {
	Name                        string                     `json:"name"`
	Version                     string                     `json:"version,omitempty"`
	RoleArn                     string                     `json:"roleArn"`
	ResourcesVpcConfig          *VpcConfigRequest          `json:"resourcesVpcConfig"`
	KubernetesNetworkConfig     *KubernetesNetworkConfig   `json:"kubernetesNetworkConfig,omitempty"`
	Logging                     *Logging                   `json:"logging,omitempty"`
	ClientRequestToken          string                     `json:"clientRequestToken,omitempty"`
	Tags                        map[string]string          `json:"tags,omitempty"`
	EncryptionConfig            []EncryptionConfig         `json:"encryptionConfig,omitempty"`
	OutpostConfig               *OutpostConfig             `json:"outpostConfig,omitempty"`
	AccessConfig                *AccessConfig              `json:"accessConfig,omitempty"`
	UpgradePolicy               *UpgradePolicy             `json:"upgradePolicy,omitempty"`
	ZonalShiftConfig            *ZonalShiftConfig          `json:"zonalShiftConfig,omitempty"`
	RemoteNetworkConfig         *RemoteNetworkConfig       `json:"remoteNetworkConfig,omitempty"`
	ComputeConfig               *ComputeConfig             `json:"computeConfig,omitempty"`
	StorageConfig               *StorageConfig             `json:"storageConfig,omitempty"`
	ControlPlaneScalingConfig   *ControlPlaneScalingConfig `json:"controlPlaneScalingConfig,omitempty"`
	DeletionProtection          bool                       `json:"deletionProtection,omitempty"`
	KubeAPIServerConfig         json.RawMessage            `json:"kubeApiServerConfig,omitempty"`
	KubeControllerManagerConfig json.RawMessage            `json:"kubeControllerManagerConfig,omitempty"`
	KubeSchedulerConfig         json.RawMessage            `json:"kubeSchedulerConfig,omitempty"`

	// What the service found and made in EC2 for the cluster.
	vpcID                  string
	clusterSecurityGroupID string
}

// CreateNodegroupRequest represents a CreateNodegroup request.
type CreateNodegroupRequest struct {
	ClusterName        string              `json:"-"`
	NodegroupName      string              `json:"nodegroupName"`
	ScalingConfig      *NodegroupScaling   `json:"scalingConfig,omitempty"`
	DiskSize           *int                `json:"diskSize,omitempty"`
	Subnets            []string            `json:"subnets"`
	InstanceTypes      []string            `json:"instanceTypes,omitempty"`
	AmiType            string              `json:"amiType,omitempty"`
	RemoteAccess       *RemoteAccessConfig `json:"remoteAccess,omitempty"`
	NodeRole           string              `json:"nodeRole"`
	Labels             map[string]string   `json:"labels,omitempty"`
	Taints             []Taint             `json:"taints,omitempty"`
	Tags               map[string]string   `json:"tags,omitempty"`
	ClientRequestToken string              `json:"clientRequestToken,omitempty"`
	LaunchTemplate     *LaunchTemplate     `json:"launchTemplate,omitempty"`
	UpdateConfig       *NodegroupUpdate    `json:"updateConfig,omitempty"`
	CapacityType       string              `json:"capacityType,omitempty"`
	Version            string              `json:"version,omitempty"`
	ReleaseVersion     string              `json:"releaseVersion,omitempty"`
	NodeRepairConfig   *NodeRepairConfig   `json:"nodeRepairConfig,omitempty"`
	WarmPoolConfig     *WarmPoolConfig     `json:"warmPoolConfig,omitempty"`

	// What the service found in EC2 and Auto Scaling for the node group.
	template         *Template
	autoScalingGroup string
}

// Response types.

// CreateClusterResponse represents a CreateCluster response.
type CreateClusterResponse struct {
	Cluster *Cluster `json:"cluster"`
}

// DeleteClusterResponse represents a DeleteCluster response.
type DeleteClusterResponse struct {
	Cluster *Cluster `json:"cluster"`
}

// DescribeClusterResponse represents a DescribeCluster response.
type DescribeClusterResponse struct {
	Cluster *Cluster `json:"cluster"`
}

// ListClustersResponse represents a ListClusters response.
type ListClustersResponse struct {
	Clusters  []string `json:"clusters"`
	NextToken *string  `json:"nextToken"`
}

// CreateNodegroupResponse represents a CreateNodegroup response.
type CreateNodegroupResponse struct {
	Nodegroup *Nodegroup `json:"nodegroup"`
}

// DeleteNodegroupResponse represents a DeleteNodegroup response.
type DeleteNodegroupResponse struct {
	Nodegroup *Nodegroup `json:"nodegroup"`
}

// DescribeNodegroupResponse represents a DescribeNodegroup response.
type DescribeNodegroupResponse struct {
	Nodegroup *Nodegroup `json:"nodegroup"`
}

// ListNodegroupsResponse represents a ListNodegroups response.
type ListNodegroupsResponse struct {
	Nodegroups []string `json:"nodegroups"`
	NextToken  *string  `json:"nextToken"`
}

// Error types.

// Error represents an EKS error.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error implements the error interface.
func (e *Error) Error() string {
	return e.Code + ": " + e.Message
}
