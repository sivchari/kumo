package documentdb

import (
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// DBCluster represents a DocumentDB database cluster.
type DBCluster struct {
	DBClusterIdentifier string
	DBClusterArn        string
	Engine              string
	EngineVersion       string
	Status              string
	MasterUsername      string
	Endpoint            string
	ReaderEndpoint      string
	Port                int32
	ClusterCreateTime   time.Time
	DBClusterMembers    []DBClusterMember
	DeletionProtection  bool
	StorageEncrypted    bool
	Tags                []Tag
	rdsapi.ClusterSettings
}

// DBClusterMember represents a member of a DocumentDB DB cluster.
type DBClusterMember struct {
	DBInstanceIdentifier          string `json:"DBInstanceIdentifier,omitempty"`
	IsClusterWriter               bool   `json:"IsClusterWriter,omitempty"`
	DBClusterParameterGroupStatus string `json:"DBClusterParameterGroupStatus,omitempty"`
}

// DBInstance represents a DocumentDB database instance.
type DBInstance struct {
	DBInstanceIdentifier string
	DBInstanceArn        string
	DBInstanceClass      string
	Engine               string
	EngineVersion        string
	DBInstanceStatus     string
	Endpoint             *Endpoint
	DBClusterIdentifier  string
	InstanceCreateTime   time.Time
	Tags                 []Tag
	rdsapi.InstanceSettings
}

// Endpoint represents a database endpoint.
type Endpoint struct {
	Address string `json:"Address,omitempty"`
	Port    int32  `json:"Port,omitempty"`
}

// Tag represents a resource tag.
type Tag = rdsapi.Tag

// Request types.

// CreateDBClusterInput represents the input for CreateDBCluster.
type CreateDBClusterInput struct {
	DBClusterIdentifier string `json:"DBClusterIdentifier"`
	Engine              string `json:"Engine,omitempty"`
	EngineVersion       string `json:"EngineVersion,omitempty"`
	MasterUsername      string `json:"MasterUsername,omitempty"`
	MasterUserPassword  string `json:"MasterUserPassword,omitempty"`
	Port                *int32 `json:"Port,omitempty"`
	DeletionProtection  bool   `json:"DeletionProtection,omitempty"`
	StorageEncrypted    bool   `json:"StorageEncrypted,omitempty"`
	Tags                []Tag  `json:"Tags,omitempty"`
	rdsapi.ClusterSettings
}

// DeleteDBClusterInput represents the input for DeleteDBCluster.
type DeleteDBClusterInput struct {
	DBClusterIdentifier string `json:"DBClusterIdentifier"`
	SkipFinalSnapshot   bool   `json:"SkipFinalSnapshot,omitempty"`
}

// DescribeDBClustersInput represents the input for DescribeDBClusters.
type DescribeDBClustersInput struct {
	DBClusterIdentifier string `json:"DBClusterIdentifier,omitempty"`
}

// ModifyDBClusterInput represents the input for ModifyDBCluster.
type ModifyDBClusterInput struct {
	DBClusterIdentifier    string `json:"DBClusterIdentifier"`
	NewDBClusterIdentifier string `json:"NewDBClusterIdentifier,omitempty"`
	EngineVersion          string `json:"EngineVersion,omitempty"`
	MasterUserPassword     string `json:"MasterUserPassword,omitempty"`
	Port                   *int32 `json:"Port,omitempty"`
	DeletionProtection     *bool  `json:"DeletionProtection,omitempty"`
	// CloudwatchLogsExportConfiguration changes the exported log types.
	CloudwatchLogsExportConfiguration *rdsapi.LogExports `json:"CloudwatchLogsExportConfiguration,omitempty"`
	rdsapi.ClusterSettings
}

// ModifyDBInstanceInput represents the input for ModifyDBInstance.
type ModifyDBInstanceInput struct {
	DBInstanceIdentifier    string `json:"DBInstanceIdentifier"`
	NewDBInstanceIdentifier string `json:"NewDBInstanceIdentifier,omitempty"`
	DBInstanceClass         string `json:"DBInstanceClass,omitempty"`
	rdsapi.InstanceSettings
}

// CreateDBInstanceInput represents the input for CreateDBInstance.
type CreateDBInstanceInput struct {
	DBInstanceIdentifier string `json:"DBInstanceIdentifier"`
	DBInstanceClass      string `json:"DBInstanceClass"`
	Engine               string `json:"Engine,omitempty"`
	DBClusterIdentifier  string `json:"DBClusterIdentifier,omitempty"`
	Tags                 []Tag  `json:"Tags,omitempty"`
	rdsapi.InstanceSettings
}

// DeleteDBInstanceInput represents the input for DeleteDBInstance.
type DeleteDBInstanceInput struct {
	DBInstanceIdentifier string `json:"DBInstanceIdentifier"`
	SkipFinalSnapshot    bool   `json:"SkipFinalSnapshot,omitempty"`
}

// DescribeDBInstancesInput represents the input for DescribeDBInstances.
type DescribeDBInstancesInput struct {
	DBInstanceIdentifier string `json:"DBInstanceIdentifier,omitempty"`
}

// Error types.

// Error represents a DocumentDB error.
type Error = service.CodedError

// ErrorResponse represents a DocumentDB error response.
type ErrorResponse struct {
	Type    string `json:"__type"`
	Message string `json:"message"`
}

// Error codes are the wire codes AWS sends. They differ from the SDK shape
// names for some errors, for example DBInstanceNotFound for
// DBInstanceNotFoundFault, and clients such as the AWS SDK and Terraform match
// on them.
const (
	errDBClusterNotFound           = "DBClusterNotFoundFault"
	errDBClusterAlreadyExists      = "DBClusterAlreadyExistsFault"
	errInvalidDBClusterState       = "InvalidDBClusterStateFault"
	errDBInstanceNotFound          = "DBInstanceNotFound"
	errDBInstanceAlreadyExists     = "DBInstanceAlreadyExists"
	errInvalidParameterValue       = "InvalidParameterValue"
	errInvalidParameterCombination = "InvalidParameterCombination"
	errMissingParameter            = "MissingParameter"
	errInternalFailure             = "InternalFailure"
)

// DB cluster states.
const (
	DBClusterStatusAvailable = "available"
	DBClusterStatusDeleting  = "deleting"
)

// DB instance states.
const (
	DBInstanceStatusAvailable = "available"
	DBInstanceStatusDeleting  = "deleting"
)
