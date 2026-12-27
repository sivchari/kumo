package ec2

import (
	"maps"
	"net/http"
)

// resourceActions are the actions on the resources added after the first
// instance, VPC and security group operations: network interfaces, Elastic IP
// addresses and EBS volumes and snapshots.
var resourceActions = []string{
	// Network interface operations
	"CreateNetworkInterface",
	"DeleteNetworkInterface",
	"DescribeNetworkInterfaces",
	// Elastic IP address operations
	"AllocateAddress",
	"ReleaseAddress",
	"AssociateAddress",
	"DisassociateAddress",
	"DescribeAddresses",
	"DescribeAddressesAttribute",
	// EBS volume operations
	"CreateVolume",
	"DeleteVolume",
	"DescribeVolumes",
	"AttachVolume",
	"DetachVolume",
	// EBS snapshot operations
	"CreateSnapshot",
	"DeleteSnapshot",
	"DescribeSnapshots",
	// Instance, key pair and NAT gateway operations
	"RebootInstances",
	"ModifyInstanceAttribute",
	"DescribeInstanceAttribute",
	"DescribeInstanceTypes",
	"MonitorInstances",
	"UnmonitorInstances",
	"DescribeInstanceCreditSpecifications",
	"ModifyInstanceCreditSpecification",
	"ModifyInstanceMetadataOptions",
	"ImportKeyPair",
	"DeleteNatGateway",
	// Route table operations
	"DeleteRouteTable",
	"DeleteRoute",
	"ReplaceRoute",
	"DisassociateRouteTable",
	"ReplaceRouteTableAssociation",
	// Launch template operations
	"CreateLaunchTemplate",
	"CreateLaunchTemplateVersion",
	"DescribeLaunchTemplates",
	"DescribeLaunchTemplateVersions",
	"ModifyLaunchTemplate",
	"DeleteLaunchTemplate",
	"DeleteLaunchTemplateVersions",
	"GetLaunchTemplateData",
}

// launchTemplateHandlers returns the handlers of the launch template actions.
func (s *Service) launchTemplateHandlers() map[string]func(http.ResponseWriter, *http.Request) {
	return map[string]func(http.ResponseWriter, *http.Request){
		"CreateLaunchTemplate":           s.CreateLaunchTemplate,
		"CreateLaunchTemplateVersion":    s.CreateLaunchTemplateVersion,
		"DescribeLaunchTemplates":        s.DescribeLaunchTemplates,
		"DescribeLaunchTemplateVersions": s.DescribeLaunchTemplateVersions,
		"ModifyLaunchTemplate":           s.ModifyLaunchTemplate,
		"DeleteLaunchTemplate":           s.DeleteLaunchTemplate,
		"DeleteLaunchTemplateVersions":   s.DeleteLaunchTemplateVersions,
		"GetLaunchTemplateData":          s.GetLaunchTemplateData,
	}
}

// resourceHandlers returns the handlers of resourceActions.
func (s *Service) resourceHandlers() map[string]func(http.ResponseWriter, *http.Request) {
	return map[string]func(http.ResponseWriter, *http.Request){
		"CreateNetworkInterface":     s.CreateNetworkInterface,
		"DeleteNetworkInterface":     s.DeleteNetworkInterface,
		"DescribeNetworkInterfaces":  s.DescribeNetworkInterfaces,
		"AllocateAddress":            s.AllocateAddress,
		"ReleaseAddress":             s.ReleaseAddress,
		"AssociateAddress":           s.AssociateAddress,
		"DisassociateAddress":        s.DisassociateAddress,
		"DescribeAddresses":          s.DescribeAddresses,
		"DescribeAddressesAttribute": s.DescribeAddressesAttribute,
		"CreateVolume":               s.CreateVolume,
		"DeleteVolume":               s.DeleteVolume,
		"DescribeVolumes":            s.DescribeVolumes,
		"AttachVolume":               s.AttachVolume,
		"DetachVolume":               s.DetachVolume,
		"CreateSnapshot":             s.CreateSnapshot,
		"DeleteSnapshot":             s.DeleteSnapshot,
		"DescribeSnapshots":          s.DescribeSnapshots,
		"RebootInstances":            s.RebootInstances,
		"ModifyInstanceAttribute":    s.ModifyInstanceAttribute,
		"DescribeInstanceAttribute":  s.DescribeInstanceAttribute,
		"DescribeInstanceTypes":      s.DescribeInstanceTypes,
		"MonitorInstances":           s.MonitorInstances,
		"UnmonitorInstances":         s.UnmonitorInstances,
		"ImportKeyPair":              s.ImportKeyPair,
		"DeleteNatGateway":           s.DeleteNatGateway,

		// Instance credit specification and instance metadata options
		"DescribeInstanceCreditSpecifications": s.DescribeInstanceCreditSpecifications,
		"ModifyInstanceCreditSpecification":    s.ModifyInstanceCreditSpecification,
		"ModifyInstanceMetadataOptions":        s.ModifyInstanceMetadataOptions,
	}
}

// allHandlers merges the handlers of the resource actions into those of the
// original operations.
func (s *Service) allHandlers(base map[string]func(http.ResponseWriter, *http.Request)) map[string]func(http.ResponseWriter, *http.Request) {
	maps.Copy(base, s.resourceHandlers())
	maps.Copy(base, s.launchTemplateHandlers())
	maps.Copy(base, s.routeTableHandlers())
	maps.Copy(base, s.networkACLHandlers())
	maps.Copy(base, s.vpcEndpointHandlers())
	maps.Copy(base, s.egressOnlyGatewayHandlers())

	return base
}
