package eks

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

const (
	statusActive   = "ACTIVE"
	statusDeleting = "DELETING"

	defaultRegion          = "us-east-1"
	defaultPlatformVersion = "eks.1"
)

// Values of members a request may leave out.
const (
	defaultServiceIpv4Cidr = "10.100.0.0/16"
	anyIPv4                = "0.0.0.0/0"
	anyIPv6                = "::/0"
	defaultInstanceType    = "t3.medium"
	defaultDiskSize        = 20
	defaultWindowsDiskSize = 50
)

// Storage defines the EKS storage interface.
type Storage interface {
	CreateCluster(ctx context.Context, req *CreateClusterRequest) (*Cluster, error)
	DeleteCluster(ctx context.Context, name string) (*Cluster, error)
	DescribeCluster(ctx context.Context, name string) (*Cluster, error)
	ListClusters(ctx context.Context, maxResults int, nextToken string) ([]string, string, error)
	CreateNodegroup(ctx context.Context, req *CreateNodegroupRequest) (*Nodegroup, error)
	DeleteNodegroup(ctx context.Context, clusterName, nodegroupName string) (*Nodegroup, error)
	DescribeNodegroup(ctx context.Context, clusterName, nodegroupName string) (*Nodegroup, error)
	ListNodegroups(ctx context.Context, clusterName string, maxResults int, nextToken string) ([]string, string, error)
}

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
	_ Storage          = (*MemoryStorage)(nil)
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data. What its methods return
// is a copy, which the caller may read while the stored resource changes.
type MemoryStorage struct {
	mu         sync.RWMutex                     `json:"-"`
	Clusters   map[string]*Cluster              `json:"clusters"`
	Nodegroups map[string]map[string]*Nodegroup `json:"nodegroups"`
	// Requests holds the digest of each create that carried a client token.
	Requests  map[string]string `json:"requests,omitempty"`
	region    string
	accountID string
	dataDir   string
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	region := os.Getenv("AWS_DEFAULT_REGION")
	if region == "" {
		region = defaultRegion
	}

	s := &MemoryStorage{
		Clusters:   make(map[string]*Cluster),
		Nodegroups: make(map[string]map[string]*Nodegroup),
		Requests:   make(map[string]string),
		region:     region,
		accountID:  service.AccountID(),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "eks", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(s)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(s)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.Clusters == nil {
		s.Clusters = make(map[string]*Cluster)
	}

	if s.Nodegroups == nil {
		s.Nodegroups = make(map[string]map[string]*Nodegroup)
	}

	if s.Requests == nil {
		s.Requests = make(map[string]string)
	}

	for name := range s.Clusters {
		if s.Nodegroups[name] == nil {
			s.Nodegroups[name] = make(map[string]*Nodegroup)
		}
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "eks", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "eks", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// clone returns a deep copy of a stored resource.
func clone[T any](stored *T) (*T, error) {
	data, err := json.Marshal(stored)
	if err != nil {
		return nil, fmt.Errorf("failed to copy: %w", err)
	}

	copied := new(T)
	if err := json.Unmarshal(data, copied); err != nil {
		return nil, fmt.Errorf("failed to copy: %w", err)
	}

	return copied, nil
}

// requestDigest tells a retry of a create from another create. It is empty for
// a request without a client token, which cannot be retried.
func requestDigest(token string, req any) (string, error) {
	if token == "" {
		return "", nil
	}

	data, err := json.Marshal(req)
	if err != nil {
		return "", fmt.Errorf("failed to read the request: %w", err)
	}

	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:]), nil
}

func clusterKey(name string) string {
	return "cluster/" + name
}

func nodegroupKey(cluster, nodegroup string) string {
	return "nodegroup/" + cluster + "/" + nodegroup
}

// rememberLocked keeps the digest of a create while the resource exists.
func (s *MemoryStorage) rememberLocked(key, digest string) {
	if digest != "" {
		s.Requests[key] = digest
	}
}

func clusterNotFound(name string) error {
	return &Error{Code: errResourceNotFound, Message: "No cluster found for name: " + name}
}

func nodegroupNotFound(name string) error {
	return &Error{Code: errResourceNotFound, Message: "No nodegroup found for name: " + name}
}

// CreateCluster creates a new EKS cluster.
func (s *MemoryStorage) CreateCluster(_ context.Context, req *CreateClusterRequest) (*Cluster, error) {
	digest, err := requestDigest(req.ClientRequestToken, req)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key := clusterKey(req.Name)

	if existing, exists := s.Clusters[req.Name]; exists {
		if digest == "" || s.Requests[key] != digest {
			return nil, &Error{Code: errResourceInUse, Message: "Cluster already exists with name: " + req.Name}
		}

		replay, err := clone(existing)
		if err != nil {
			return nil, err
		}

		replay.replayed = true

		return replay, nil
	}

	cluster := s.buildCluster(req)

	s.Clusters[req.Name] = cluster
	s.Nodegroups[req.Name] = make(map[string]*Nodegroup)
	s.rememberLocked(key, digest)

	s.saveLocked()

	return clone(cluster)
}

// buildCluster builds a Cluster from a CreateClusterRequest.
func (s *MemoryStorage) buildCluster(req *CreateClusterRequest) *Cluster {
	now := NewEpochTime(time.Now())

	version := req.Version
	if version == "" {
		version = defaultKubernetesVersion
	}

	clusterArn := fmt.Sprintf("arn:aws:eks:%s:%s:cluster/%s", s.region, s.accountID, req.Name)
	endpoint := fmt.Sprintf("https://%s.gr7.%s.eks.amazonaws.com", uuid.New().String()[:8], s.region)
	oidcIssuer := fmt.Sprintf("https://oidc.eks.%s.amazonaws.com/id/%s", s.region, uuid.New().String()[:32])
	caData := base64.StdEncoding.EncodeToString([]byte("fake-certificate-authority-data"))

	return &Cluster{
		Name:                        req.Name,
		Arn:                         clusterArn,
		CreatedAt:                   &now,
		Version:                     version,
		Endpoint:                    endpoint,
		RoleArn:                     req.RoleArn,
		ResourcesVpcConfig:          buildVpcConfig(req),
		KubernetesNetworkConfig:     buildNetworkConfig(req.KubernetesNetworkConfig),
		Identity:                    &Identity{Oidc: &OIDC{Issuer: oidcIssuer}},
		Status:                      statusActive,
		CertificateAuthority:        &Certificate{Data: caData},
		PlatformVersion:             defaultPlatformVersion,
		Tags:                        req.Tags,
		EncryptionConfig:            req.EncryptionConfig,
		Health:                      &ClusterHealth{},
		Logging:                     req.Logging,
		OutpostConfig:               req.OutpostConfig,
		AccessConfig:                buildAccessConfig(req.AccessConfig),
		UpgradePolicy:               buildUpgradePolicy(req.UpgradePolicy),
		ZonalShiftConfig:            req.ZonalShiftConfig,
		RemoteNetworkConfig:         req.RemoteNetworkConfig,
		ComputeConfig:               req.ComputeConfig,
		StorageConfig:               req.StorageConfig,
		ControlPlaneScalingConfig:   req.ControlPlaneScalingConfig,
		DeletionProtection:          req.DeletionProtection,
		KubeAPIServerConfig:         req.KubeAPIServerConfig,
		KubeControllerManagerConfig: req.KubeControllerManagerConfig,
		KubeSchedulerConfig:         req.KubeSchedulerConfig,
	}
}

// buildVpcConfig returns the VPC configuration of a new cluster.
func buildVpcConfig(req *CreateClusterRequest) *VpcConfigResponse {
	vpc := req.ResourcesVpcConfig
	if vpc == nil {
		return nil
	}

	config := &VpcConfigResponse{
		SubnetIDs:              vpc.SubnetIDs,
		SecurityGroupIDs:       vpc.SecurityGroupIDs,
		ClusterSecurityGroupID: req.clusterSecurityGroupID,
		VpcID:                  req.vpcID,
		EndpointPublicAccess:   true,
		PublicAccessCidrs:      vpc.PublicAccessCidrs,
		ControlPlaneEgressMode: vpc.ControlPlaneEgressMode,
	}

	if vpc.EndpointPublicAccess != nil {
		config.EndpointPublicAccess = *vpc.EndpointPublicAccess
	}

	if vpc.EndpointPrivateAccess != nil {
		config.EndpointPrivateAccess = *vpc.EndpointPrivateAccess
	}

	if len(config.PublicAccessCidrs) == 0 {
		config.PublicAccessCidrs = []string{anyIPv4}

		if req.KubernetesNetworkConfig != nil && req.KubernetesNetworkConfig.IPFamily == ipFamilyIPv6 {
			config.PublicAccessCidrs = append(config.PublicAccessCidrs, anyIPv6)
		}
	}

	return config
}

// buildNetworkConfig returns the Kubernetes network of a new cluster, which has
// the service CIDR of its IP family.
func buildNetworkConfig(req *KubernetesNetworkConfig) *KubernetesNetworkConfig {
	config := &KubernetesNetworkConfig{IPFamily: ipFamilyIPv4}
	if req != nil {
		*config = *req
		if config.IPFamily == "" {
			config.IPFamily = ipFamilyIPv4
		}
	}

	if config.IPFamily == ipFamilyIPv6 {
		random := strings.ReplaceAll(uuid.New().String(), "-", "")
		config.ServiceIpv6Cidr = fmt.Sprintf("fd%s:%s:%s::/108", random[:2], random[2:6], random[6:10])

		return config
	}

	// The IPv6 CIDR is the cluster's to choose.
	config.ServiceIpv6Cidr = ""

	if config.ServiceIpv4Cidr == "" {
		config.ServiceIpv4Cidr = defaultServiceIpv4Cidr
	}

	return config
}

func buildAccessConfig(req *AccessConfig) *AccessConfig {
	admin := true
	config := &AccessConfig{AuthenticationMode: authenticationConfigMap, BootstrapClusterCreatorAdminPermissions: &admin}

	if req == nil {
		return config
	}

	if req.AuthenticationMode != "" {
		config.AuthenticationMode = req.AuthenticationMode
	}

	if req.BootstrapClusterCreatorAdminPermissions != nil {
		config.BootstrapClusterCreatorAdminPermissions = req.BootstrapClusterCreatorAdminPermissions
	}

	return config
}

func buildUpgradePolicy(req *UpgradePolicy) *UpgradePolicy {
	if req == nil || req.SupportType == "" {
		return &UpgradePolicy{SupportType: supportExtended}
	}

	return req
}

// DeleteCluster deletes an EKS cluster.
func (s *MemoryStorage) DeleteCluster(_ context.Context, name string) (*Cluster, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cluster, exists := s.Clusters[name]
	if !exists {
		return nil, clusterNotFound(name)
	}

	if cluster.DeletionProtection {
		return nil, &Error{Code: errInvalidRequest, Message: "Cluster has deletion protection enabled: " + name}
	}

	if len(s.Nodegroups[name]) > 0 {
		return nil, &Error{Code: errResourceInUse, Message: "Cluster has nodegroups attached"}
	}

	cluster.Status = statusDeleting

	delete(s.Clusters, name)
	delete(s.Nodegroups, name)
	delete(s.Requests, clusterKey(name))

	s.saveLocked()

	return cluster, nil
}

// DescribeCluster describes an EKS cluster.
func (s *MemoryStorage) DescribeCluster(_ context.Context, name string) (*Cluster, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cluster, exists := s.Clusters[name]
	if !exists {
		return nil, clusterNotFound(name)
	}

	return clone(cluster)
}

// ListClusters returns a page of cluster names in name order.
func (s *MemoryStorage) ListClusters(_ context.Context, maxResults int, nextToken string) ([]string, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	names := make([]string, 0, len(s.Clusters))
	for name := range s.Clusters {
		names = append(names, name)
	}

	return pageOf(names, "clusters", maxResults, nextToken)
}

// CreateNodegroup creates a new EKS node group.
func (s *MemoryStorage) CreateNodegroup(_ context.Context, req *CreateNodegroupRequest) (*Nodegroup, error) {
	digest, err := requestDigest(req.ClientRequestToken, req)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cluster, exists := s.Clusters[req.ClusterName]
	if !exists {
		return nil, clusterNotFound(req.ClusterName)
	}

	key := nodegroupKey(req.ClusterName, req.NodegroupName)

	if existing, exists := s.Nodegroups[req.ClusterName][req.NodegroupName]; exists {
		if digest == "" || s.Requests[key] != digest {
			return nil, &Error{Code: errResourceInUse, Message: "Nodegroup already exists with name: " + req.NodegroupName}
		}

		replay, err := clone(existing)
		if err != nil {
			return nil, err
		}

		replay.replayed = true

		return replay, nil
	}

	nodegroup := s.buildNodegroup(req, cluster.Version)

	s.Nodegroups[req.ClusterName][req.NodegroupName] = nodegroup
	s.rememberLocked(key, digest)

	s.saveLocked()

	return clone(nodegroup)
}

// buildNodegroup builds a Nodegroup from a CreateNodegroupRequest. What a
// launch template describes is left out of it.
func (s *MemoryStorage) buildNodegroup(req *CreateNodegroupRequest, clusterVersion string) *Nodegroup {
	now := NewEpochTime(time.Now())
	nodegroupArn := fmt.Sprintf("arn:aws:eks:%s:%s:nodegroup/%s/%s/%s",
		s.region, s.accountID, req.ClusterName, req.NodegroupName, uuid.New().String()[:8])

	nodegroup := &Nodegroup{
		NodegroupName:    req.NodegroupName,
		NodegroupArn:     nodegroupArn,
		ClusterName:      req.ClusterName,
		Version:          clusterVersion,
		ReleaseVersion:   req.ReleaseVersion,
		CreatedAt:        &now,
		ModifiedAt:       &now,
		Status:           statusActive,
		CapacityType:     req.CapacityType,
		ScalingConfig:    buildScaling(req.ScalingConfig),
		InstanceTypes:    req.InstanceTypes,
		Subnets:          req.Subnets,
		RemoteAccess:     req.RemoteAccess,
		AmiType:          req.AmiType,
		NodeRole:         req.NodeRole,
		Labels:           req.Labels,
		Taints:           req.Taints,
		DiskSize:         req.DiskSize,
		UpdateConfig:     req.UpdateConfig,
		LaunchTemplate:   req.LaunchTemplate,
		NodeRepairConfig: req.NodeRepairConfig,
		WarmPoolConfig:   req.WarmPoolConfig,
		Tags:             req.Tags,
		Health:           &NodegroupHealth{},
	}

	if nodegroup.CapacityType == "" {
		nodegroup.CapacityType = capacityOnDemand
	}

	if template := req.template; template != nil {
		nodegroup.LaunchTemplate = &LaunchTemplate{ID: template.ID, Name: template.Name, Version: template.Version}

		if template.ImageID != "" {
			nodegroup.AmiType, nodegroup.ReleaseVersion = amiTypeCustom, template.ImageID
		}
	}

	if nodegroup.AmiType == "" {
		nodegroup.AmiType = amiTypeAL2023
	}

	if nodegroup.ReleaseVersion == "" {
		nodegroup.ReleaseVersion = clusterVersion + "-20231116"
	}

	if req.LaunchTemplate == nil {
		fillWithoutTemplate(nodegroup)
	}

	if req.autoScalingGroup != "" {
		nodegroup.Resources = &NodegroupResources{AutoScalingGroups: []AutoScalingGroup{{Name: req.autoScalingGroup}}}
	}

	return nodegroup
}

// buildScaling returns the sizes of a new node group, which the request gives
// all or none of.
func buildScaling(req *NodegroupScaling) *NodegroupScaling {
	if req != nil && req.MaxSize != nil {
		return req
	}

	minSize, maxSize, desiredSize := 1, 2, 1

	return &NodegroupScaling{MinSize: &minSize, MaxSize: &maxSize, DesiredSize: &desiredSize}
}

// fillWithoutTemplate sets what EKS chooses for a node group that has no launch
// template.
func fillWithoutTemplate(nodegroup *Nodegroup) {
	if len(nodegroup.InstanceTypes) == 0 {
		nodegroup.InstanceTypes = []string{defaultInstanceType}
	}

	if nodegroup.DiskSize == nil {
		size := defaultDiskSize
		if strings.HasPrefix(nodegroup.AmiType, amiTypeWindowsPrefix) {
			size = defaultWindowsDiskSize
		}

		nodegroup.DiskSize = &size
	}
}

// DeleteNodegroup deletes an EKS node group.
func (s *MemoryStorage) DeleteNodegroup(_ context.Context, clusterName, nodegroupName string) (*Nodegroup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Clusters[clusterName]; !exists {
		return nil, clusterNotFound(clusterName)
	}

	nodegroup, exists := s.Nodegroups[clusterName][nodegroupName]
	if !exists {
		return nil, nodegroupNotFound(nodegroupName)
	}

	nodegroup.Status = statusDeleting

	delete(s.Nodegroups[clusterName], nodegroupName)
	delete(s.Requests, nodegroupKey(clusterName, nodegroupName))

	s.saveLocked()

	return nodegroup, nil
}

// DescribeNodegroup describes an EKS node group.
func (s *MemoryStorage) DescribeNodegroup(_ context.Context, clusterName, nodegroupName string) (*Nodegroup, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, exists := s.Clusters[clusterName]; !exists {
		return nil, clusterNotFound(clusterName)
	}

	nodegroup, exists := s.Nodegroups[clusterName][nodegroupName]
	if !exists {
		return nil, nodegroupNotFound(nodegroupName)
	}

	return clone(nodegroup)
}

// ListNodegroups returns a page of a cluster's node group names in name order.
func (s *MemoryStorage) ListNodegroups(_ context.Context, clusterName string, maxResults int, nextToken string) ([]string, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, exists := s.Clusters[clusterName]; !exists {
		return nil, "", clusterNotFound(clusterName)
	}

	names := make([]string, 0, len(s.Nodegroups[clusterName]))
	for name := range s.Nodegroups[clusterName] {
		names = append(names, name)
	}

	return pageOf(names, "nodegroups "+clusterName, maxResults, nextToken)
}
