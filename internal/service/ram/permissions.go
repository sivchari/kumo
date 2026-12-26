package ram

import (
	"slices"
	"strings"
	"time"
)

// Resource types that can be shared.
const (
	typeCodeBuildProject      = "codebuild:Project"
	typeCodeBuildReportGroup  = "codebuild:ReportGroup"
	typeEC2PrefixList         = "ec2:PrefixList"
	typeEC2Subnet             = "ec2:Subnet"
	typeEC2TransitGateway     = "ec2:TransitGateway"
	typeEC2MulticastDomain    = "ec2:TransitGatewayMulticastDomain"
	typeGlueCatalog           = "glue:Catalog"
	typeGlueDatabase          = "glue:Database"
	typeGlueTable             = "glue:Table"
	typeLicenseConfiguration  = "license-manager:LicenseConfiguration"
	typeRDSCluster            = "rds:Cluster"
	typeRoute53ResolverRule   = "route53resolver:ResolverRule"
	typeSSMParameter          = "ssm:Parameter"
	managedPermissionPrefix   = "arn:aws:ram::aws:permission/"
	permissionTypeAWSManaged  = "AWS_MANAGED"
	managedPermissionsVersion = "1"
)

// managedPermission is a permission that AWS manages. Every one is at version 1
// and is its own default version.
type managedPermission struct {
	name         string
	resourceType string
	// isDefault says that the permission is attached to a share that gets a
	// resource of the type without naming a permission.
	isDefault bool
	// created is zero when AWS's value is not known.
	created time.Time
	// policy is empty when kumo has no verified copy of the document.
	policy string
}

func (p *managedPermission) arn() string {
	return managedPermissionPrefix + p.name
}

func published(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// managedPermissions is the catalog of AWS managed permissions, ordered by
// name. A resource type is shareable when it has a default permission here.
var managedPermissions = []managedPermission{
	{
		name: "AWSRAMDefaultPermissionCodeBuildProject", resourceType: typeCodeBuildProject, isDefault: true,
		created: published(2022, time.June, 30),
		policy:  `{"Effect":"Allow","Action":["codebuild:BatchGetBuilds","codebuild:BatchGetProjects","codebuild:ListBuildsForProject"]}`,
	},
	{
		name: "AWSRAMDefaultPermissionCodeBuildReportGroup", resourceType: typeCodeBuildReportGroup, isDefault: true,
		created: published(2022, time.June, 30),
		policy: `{"Effect":"Allow","Action":["codebuild:BatchGetReports","codebuild:BatchGetReportGroups",` +
			`"codebuild:ListReportsForReportGroup","codebuild:DescribeTestCases"]}`,
	},
	{
		name: "AWSRAMDefaultPermissionGlueCatalog", resourceType: typeGlueCatalog, isDefault: true,
		created: published(2022, time.June, 30),
		policy: `{"Effect":"Allow","Action":["glue:GetTable", "glue:GetTableVersion", "glue:GetTableVersions", ` +
			`"glue:GetPartition", "glue:GetPartitions", "glue:BatchGetPartition", "glue:GetDatabase", ` +
			`"glue:GetTables", "glue:GetDatabases", "glue:SearchTables"]}`,
	},
	{
		name: "AWSRAMDefaultPermissionGlueDatabase", resourceType: typeGlueDatabase, isDefault: true,
		created: published(2022, time.June, 30),
		policy: `{"Effect":"Allow","Action":["glue:GetTable", "glue:GetTableVersion", "glue:GetTableVersions", ` +
			`"glue:GetPartition", "glue:GetPartitions", "glue:BatchGetPartition", "glue:GetDatabase", ` +
			`"glue:GetDatabases", "glue:GetTables", "glue:SearchTables"]}`,
	},
	{
		name: "AWSRAMDefaultPermissionGlueTable", resourceType: typeGlueTable, isDefault: true,
		created: published(2022, time.June, 30),
		policy: `{"Effect":"Allow","Action":["glue:GetTable", "glue:GetTableVersion", "glue:GetTableVersions", ` +
			`"glue:GetPartition", "glue:GetPartitions", "glue:BatchGetPartition", "glue:SearchTables"]}`,
	},
	{
		name: "AWSRAMDefaultPermissionLicenseConfiguration", resourceType: typeLicenseConfiguration, isDefault: true,
		created: published(2024, time.January, 31),
	},
	{
		name: "AWSRAMDefaultPermissionPrefixList", resourceType: typeEC2PrefixList, isDefault: true,
		created: published(2022, time.June, 30),
	},
	{
		name: "AWSRAMDefaultPermissionRDSCluster", resourceType: typeRDSCluster, isDefault: true,
		created: published(2022, time.June, 30),
	},
	{
		name: "AWSRAMDefaultPermissionResolverRule", resourceType: typeRoute53ResolverRule, isDefault: true,
		created: published(2022, time.June, 30),
	},
	{
		name: "AWSRAMDefaultPermissionSSMParameterReadOnly", resourceType: typeSSMParameter, isDefault: true,
		created: published(2023, time.November, 14),
		policy:  `{"Effect":"Allow","Action":["ssm:GetParameter", "ssm:GetParameters", "ssm:DescribeParameters"]}`,
	},
	{
		name: "AWSRAMDefaultPermissionSubnet", resourceType: typeEC2Subnet, isDefault: true,
		created: published(2024, time.October, 30),
		policy:  subnetPolicy,
	},
	{name: "AWSRAMDefaultPermissionTransitGateway", resourceType: typeEC2TransitGateway, isDefault: true},
	{
		name: "AWSRAMDefaultPermissionTransitGatewayMulticastDomain", resourceType: typeEC2MulticastDomain,
		isDefault: true, created: published(2022, time.June, 30),
	},
	{
		name: "AWSRAMPermissionSSMParameterReadOnlyWithHistory", resourceType: typeSSMParameter,
		created: published(2023, time.November, 14),
		policy: `{"Effect":"Allow","Action":["ssm:GetParameter", "ssm:GetParameters", "ssm:DescribeParameters", ` +
			`"ssm:GetParameterHistory"]}`,
	},
}

// subnetPolicy repeats two actions, as the document AWS publishes does.
const subnetPolicy = `{"Effect":"Allow","Action":["ec2:AssignIpv6Address","ec2:AssignPrivateIpAddress",` +
	`"ec2:AssociateAddress","ec2:AssociateSecurityGroupVpc","ec2:AttachClassicLinkVpc",` +
	`"ec2:AttachNetworkInterface","ec2:AuthorizeSecurityGroupEgress","ec2:AuthorizeSecurityGroupIngress",` +
	`"ec2:CreateFlowLogs","ec2:CreateNetworkInterface","ec2:CreateNetworkInterfacePermission",` +
	`"ec2:CreateSecurityGroup","ec2:CreateTags","ec2:DeleteFlowLogs","ec2:DeleteNetworkInterface",` +
	`"ec2:DeleteNetworkInterface","ec2:DeleteNetworkInterfacePermission",` +
	`"ec2:DeleteNetworkInterfacePermission","ec2:DeleteSecurityGroup","ec2:DeleteTags",` +
	`"ec2:DescribeAddresses","ec2:DescribeClassicLinkInstances","ec2:DescribeDhcpOptions",` +
	`"ec2:DescribeFlowLogs","ec2:DescribeInstances","ec2:DescribeInternetGateways",` +
	`"ec2:DescribeNetworkAcls","ec2:DescribeNetworkInterfaceAttribute",` +
	`"ec2:DescribeNetworkInterfacePermissions","ec2:DescribeNetworkInterfaces","ec2:DescribeRouteTables",` +
	`"ec2:DescribeSecurityGroupRules","ec2:DescribeSecurityGroups",` +
	`"ec2:DescribeSecurityGroupVpcAssociations","ec2:DescribeStaleSecurityGroups","ec2:DescribeSubnets",` +
	`"ec2:DescribeVpcAttribute","ec2:DescribeVpcs","ec2:DetachClassicLinkVpc",` +
	`"ec2:DetachNetworkInterface","ec2:DisassociateAddress","ec2:DisassociateSecurityGroupVpc",` +
	`"ec2:GetSecurityGroupsForVpc","ec2:GetSubnetCidrReservations","ec2:ModifyNetworkInterfaceAttribute",` +
	`"ec2:ModifySecurityGroupRules","ec2:ResetNetworkInterfaceAttribute","ec2:RevokeSecurityGroupEgress",` +
	`"ec2:RevokeSecurityGroupIngress","ec2:RunInstances","ec2:StartInstances","ec2:StopInstances",` +
	`"ec2:TerminateInstances","ec2:UnassignIpv6Address","ec2:UnassignPrivateIpAddress",` +
	`"ec2:UpdateSecurityGroupRuleDescriptionsEgress","ec2:UpdateSecurityGroupRuleDescriptionsIngress"]}`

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
	i := slices.IndexFunc(managedPermissions, func(p managedPermission) bool {
		return strings.EqualFold(p.resourceType, resourceType)
	})
	if i < 0 {
		return "", false
	}

	return managedPermissions[i].resourceType, true
}
