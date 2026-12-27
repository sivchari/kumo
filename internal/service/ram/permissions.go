package ram

import (
	"slices"
	"strings"
)

// Resource types that can be shared, spelled as in
// https://docs.aws.amazon.com/ram/latest/userguide/shareable.html.
const (
	typeCodeBuildProject     = "codebuild:Project"
	typeCodeBuildReportGroup = "codebuild:ReportGroup"
	typeEC2PrefixList        = "ec2:PrefixList"
	typeEC2Subnet            = "ec2:Subnet"
	typeEC2TransitGateway    = "ec2:TransitGateway"
	typeEC2MulticastDomain   = "ec2:TransitGatewayMulticastDomain"
	typeGlueCatalog          = "glue:Catalog"
	typeGlueDatabase         = "glue:Database"
	typeGlueTable            = "glue:Table"
	typeLicenseConfiguration = "license-manager:LicenseConfiguration"
	typeRDSCluster           = "rds:Cluster"
	typeRoute53ResolverRule  = "route53resolver:ResolverRule"
	typeSSMParameter         = "ssm:Parameter"
)

const (
	managedPermissionPrefix  = "arn:aws:ram::aws:permission/"
	permissionTypeAWSManaged = "AWS_MANAGED"
)

// managedPermission is a permission that AWS manages. kumo has one version of
// each, which is its default version.
type managedPermission struct {
	name         string
	resourceType string
	version      int
	// isDefault says that the permission is attached to a share that gets a
	// resource of the type without naming a permission.
	isDefault bool
	// policy is empty when no AWS page lists the actions of the permission.
	policy string
}

func (p *managedPermission) arn() string {
	return managedPermissionPrefix + p.name
}

// managedPermissions holds a selection of the AWS managed permissions that AWS
// documentation names, ordered by name. It is not the whole set that AWS offers,
// so a permission or a default that is missing here may well exist in AWS.
var managedPermissions = []managedPermission{
	// https://docs.aws.amazon.com/cli/latest/reference/ram/list-permissions.html
	{name: "AWSRAMDefaultPermissionGlueDatabase", resourceType: typeGlueDatabase, version: 1, isDefault: true},
	// https://docs.aws.amazon.com/cli/latest/reference/ram/list-resource-share-permissions.html
	{
		name: "AWSRAMDefaultPermissionLicenseConfiguration", resourceType: typeLicenseConfiguration, version: 1,
		isDefault: true,
	},
	// https://docs.aws.amazon.com/systems-manager/latest/userguide/parameter-store-shared-parameters.html
	{
		name: "AWSRAMDefaultPermissionSSMParameterReadOnly", resourceType: typeSSMParameter, version: 1, isDefault: true,
		policy: `{"Effect":"Allow","Action":["ssm:DescribeParameters","ssm:GetParameter","ssm:GetParameters"]}`,
	},
	// https://docs.aws.amazon.com/ram/latest/userguide/security-ram-permissions.html
	{name: "AWSRAMDefaultPermissionSubnet", resourceType: typeEC2Subnet, version: 1, isDefault: true},
	// https://docs.aws.amazon.com/cli/latest/reference/ram/list-permissions.html
	{name: "AWSRAMPermissionGlueAllTablesReadWriteForDatabase", resourceType: typeGlueDatabase, version: 2},
	{name: "AWSRAMPermissionGlueDatabaseReadWrite", resourceType: typeGlueDatabase, version: 2},
	{name: "AWSRAMPermissionGlueTableReadWriteForDatabase", resourceType: typeGlueDatabase, version: 2},
	// https://docs.aws.amazon.com/systems-manager/latest/userguide/parameter-store-shared-parameters.html
	{
		name: "AWSRAMPermissionSSMParameterReadOnlyWithHistory", resourceType: typeSSMParameter, version: 1,
		policy: `{"Effect":"Allow","Action":["ssm:DescribeParameters","ssm:GetParameter","ssm:GetParameters",` +
			`"ssm:GetParameterHistory"]}`,
	},
}

// findPermission returns the managed permission with the ARN.
func findPermission(arn string) (*managedPermission, bool) {
	i := slices.IndexFunc(managedPermissions, func(p managedPermission) bool { return p.arn() == arn })
	if i < 0 {
		return nil, false
	}

	return &managedPermissions[i], true
}

// defaultPermission returns the permission a resource of the type gets.
func defaultPermission(resourceType string) (*managedPermission, bool) {
	i := slices.IndexFunc(managedPermissions, func(p managedPermission) bool {
		return p.isDefault && p.resourceType == resourceType
	})
	if i < 0 {
		return nil, false
	}

	return &managedPermissions[i], true
}

// shareableType returns the resource type spelled as AWS does, matching it
// without regard to case.
func shareableType(resourceType string) (string, bool) {
	for _, known := range resourceKinds {
		if strings.EqualFold(known, resourceType) {
			return known, true
		}
	}

	return "", false
}
