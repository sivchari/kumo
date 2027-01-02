package eks

import "context"

// Subnet is what EC2 knows about a subnet.
type Subnet struct {
	ID               string
	VpcID            string
	AvailabilityZone string
}

// Network is the part of EC2 clusters and node groups need. Its methods fail
// with an *Error if what they are asked about does not exist.
type Network interface {
	// Subnets returns the subnets of the IDs in the same order.
	Subnets(ctx context.Context, ids []string) ([]Subnet, error)
	// SecurityGroupVPC returns the VPC of the security group.
	SecurityGroupVPC(ctx context.Context, id string) (string, error)
	// CreateClusterSecurityGroup creates the security group EKS gives a
	// cluster and returns its ID.
	CreateClusterSecurityGroup(ctx context.Context, cluster, vpcID string) (string, error)
	// DeleteSecurityGroup deletes the group. A group that does not exist is
	// not an error.
	DeleteSecurityGroup(ctx context.Context, id string) error
}

// Template is what EKS reads from a launch template version.
type Template struct {
	ID      string
	Name    string
	Version string
	// ImageID is set when the template brings its own AMI.
	ImageID      string
	InstanceType string
}

// Nodes describes the instances of a node group.
type Nodes struct {
	// Group names the Auto Scaling group and the launch template of the nodes.
	Group                  string
	ClusterName            string
	NodegroupName          string
	ClusterSecurityGroupID string
	// LaunchTemplate is the template of the caller, or nil.
	LaunchTemplate *LaunchTemplate
	InstanceType   string
	AmiType        string
	Spot           bool
	Subnets        []string
	MinSize        int
	MaxSize        int
	DesiredSize    int
}

// Compute runs the instances of node groups, as EC2 and Auto Scaling do.
type Compute interface {
	// LaunchTemplate returns the version the specification names. It fails
	// with an *Error if there is none.
	LaunchTemplate(ctx context.Context, spec *LaunchTemplate) (*Template, error)
	// CreateNodes creates the Auto Scaling group of a node group.
	CreateNodes(ctx context.Context, nodes *Nodes) error
	// DeleteNodes deletes the group with its instances. A group that does not
	// exist is not an error.
	DeleteNodes(ctx context.Context, group string) error
}

// SetNetwork connects the service to the network of EC2. Without it subnets
// and security groups are taken as they are named.
func (s *Service) SetNetwork(network Network) {
	s.network = network
}

// SetCompute connects the service to what runs nodes. Without it node groups
// have no Auto Scaling group.
func (s *Service) SetCompute(compute Compute) {
	s.compute = compute
}

// InvalidParameter returns the error a Network or Compute answers with when a
// request names something that cannot be used.
func InvalidParameter(message string) error {
	return &Error{Code: errInvalidParameter, Message: message}
}
