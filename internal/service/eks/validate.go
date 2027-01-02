package eks

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Values the API gives a meaning to beyond being allowed.
const (
	ipFamilyIPv4 = "ipv4"
	ipFamilyIPv6 = "ipv6"

	capacityOnDemand = "ON_DEMAND"
	capacitySpot     = "SPOT"

	amiTypeAL2023        = "AL2023_x86_64_STANDARD"
	amiTypeCustom        = "CUSTOM"
	amiTypeWindowsPrefix = "WINDOWS_"

	authenticationConfigMap = "CONFIG_MAP"
	supportExtended         = "EXTENDED"
)

var (
	clusterNamePattern   = regexp.MustCompile(`^[0-9A-Za-z][A-Za-z0-9\-_]{0,99}$`)
	nodegroupNamePattern = regexp.MustCompile(`^[0-9A-Za-z][A-Za-z0-9\-_]{0,62}$`)
	roleARNPattern       = regexp.MustCompile(`^arn:aws[a-z-]*:iam::\d{12}:role/[\w+=,.@/-]+$`)
	outpostARNPattern    = regexp.MustCompile(`^arn:aws[a-z-]*:outposts:[a-z0-9-]+:\d{12}:outpost/[A-Za-z0-9-]+$`)

	privateNetworks = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
	}
)

var (
	authenticationModes = []string{"API", "API_AND_CONFIG_MAP", authenticationConfigMap}
	supportTypes        = []string{"STANDARD", supportExtended}
	logTypes            = []string{"api", "audit", "authenticator", "controllerManager", "scheduler"}
	controlPlaneTiers   = []string{"standard", "tier-xl", "tier-2xl", "tier-4xl", "tier-8xl"}
	egressModes         = []string{"AWS_MANAGED", "CUSTOMER_ROUTED", "CUSTOMER_ISOLATED"}
	etcdSpreadLevels    = []string{"host", "rack"}
	capacityTypes       = []string{capacityOnDemand, capacitySpot, "CAPACITY_BLOCK"}
	taintEffects        = []string{"NO_SCHEDULE", "NO_EXECUTE", "PREFER_NO_SCHEDULE"}
	updateStrategies    = []string{"DEFAULT", "MINIMAL"}
	repairActions       = []string{"Replace", "Reboot", "NoAction"}
	warmPoolStates      = []string{"STOPPED", "RUNNING", "HIBERNATED"}
	amiTypes            = []string{
		"AL2_x86_64", "AL2_x86_64_GPU", "AL2_ARM_64", amiTypeCustom,
		"BOTTLEROCKET_ARM_64", "BOTTLEROCKET_x86_64", "BOTTLEROCKET_ARM_64_FIPS", "BOTTLEROCKET_x86_64_FIPS",
		"BOTTLEROCKET_ARM_64_NVIDIA", "BOTTLEROCKET_x86_64_NVIDIA",
		"WINDOWS_CORE_2019_x86_64", "WINDOWS_FULL_2019_x86_64", "WINDOWS_CORE_2022_x86_64", "WINDOWS_FULL_2022_x86_64",
		amiTypeAL2023, "AL2023_ARM_64_STANDARD", "AL2023_x86_64_NEURON", "AL2023_x86_64_NVIDIA", "AL2023_ARM_64_NVIDIA",
	}
)

// Limits the API documents.
const (
	maxSecurityGroups = 5
	maxTags           = 50
	maxTagKey         = 128
	maxTagValue       = 256
	maxLabel          = 63
	maxInstanceTypes  = 20
	// maxShare is the largest count or percentage of nodes updated or
	// repaired at once.
	maxShare = 100
)

// invalid returns an InvalidParameterException.
func invalid(format string, args ...any) error {
	return &Error{Code: errInvalidParameter, Message: fmt.Sprintf(format, args...)}
}

// oneOf refuses a value that is set and not among the allowed ones.
func oneOf(member, value string, allowed []string) error {
	if value == "" || slices.Contains(allowed, value) {
		return nil
	}

	return invalid("%s %q is not one of %s", member, value, strings.Join(allowed, ", "))
}

// checkShare refuses a value that is set and outside [1, maxShare].
func checkShare(member string, value *int) error {
	if value == nil || (*value >= 1 && *value <= maxShare) {
		return nil
	}

	return invalid("%s must be between 1 and %d", member, maxShare)
}

// atLeast refuses a value that is set and below low.
func atLeast(member string, value *int, low int) error {
	if value == nil || *value >= low {
		return nil
	}

	return invalid("%s must be at least %d", member, low)
}

// lengthWithin refuses a string of fewer than low or more than high characters.
func lengthWithin(member, value string, low, high int) error {
	if n := utf8.RuneCountInString(value); n < low || n > high {
		return invalid("%s must be %d to %d characters long", member, low, high)
	}

	return nil
}

func checkRoleARN(member, arn string) error {
	if !roleARNPattern.MatchString(arn) {
		return invalid("%s %q is not the ARN of an IAM role", member, arn)
	}

	return nil
}

func checkTags(tags map[string]string) error {
	if len(tags) > maxTags {
		return invalid("A resource has at most %d tags", maxTags)
	}

	for key, value := range tags {
		if err := lengthWithin("A tag key", key, 1, maxTagKey); err != nil {
			return err
		}

		if err := lengthWithin("A tag value", value, 0, maxTagValue); err != nil {
			return err
		}
	}

	return nil
}

// checkCreateCluster checks what a CreateCluster request can be checked for
// without looking anything up.
func checkCreateCluster(req *CreateClusterRequest) error {
	if !clusterNamePattern.MatchString(req.Name) {
		return invalid("Cluster name %q must start with a letter or digit, hold only letters, digits, hyphens and underscores, and be at most 100 characters", req.Name)
	}

	if err := checkRoleARN("roleArn", req.RoleArn); err != nil {
		return err
	}

	if req.Version != "" && !slices.Contains(supportedVersions, req.Version) {
		return invalid("unsupported Kubernetes version %s", req.Version)
	}

	checks := []func(*CreateClusterRequest) error{
		checkVpcConfig, checkNetworkConfig, checkRemoteNetworks, checkOutpost, checkEncryption, checkClusterEnums,
	}
	for _, check := range checks {
		if err := check(req); err != nil {
			return err
		}
	}

	return checkTags(req.Tags)
}

func checkVpcConfig(req *CreateClusterRequest) error {
	vpc := req.ResourcesVpcConfig
	if vpc == nil {
		return invalid("resourcesVpcConfig is required")
	}

	if len(vpc.SubnetIDs) < minSubnets {
		return invalid("Subnets specified must be in at least two different availability zones")
	}

	if len(vpc.SecurityGroupIDs) > maxSecurityGroups {
		return invalid("At most %d security groups can be specified", maxSecurityGroups)
	}

	ipv6 := req.KubernetesNetworkConfig != nil && req.KubernetesNetworkConfig.IPFamily == ipFamilyIPv6

	for _, cidr := range vpc.PublicAccessCidrs {
		prefix, err := netip.ParsePrefix(cidr)
		if err != nil {
			return invalid("publicAccessCidrs holds %q, which is not a CIDR block", cidr)
		}

		if !prefix.Addr().Is4() && !ipv6 {
			return invalid("IPv6 CIDR blocks cannot be added to an IPv4 cluster")
		}
	}

	return oneOf("controlPlaneEgressMode", vpc.ControlPlaneEgressMode, egressModes)
}

// privateIPv4 reports whether cidr is a private IPv4 block with a prefix length
// in [shortest, longest].
func privateIPv4(cidr string, shortest, longest int) bool {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil || prefix.Bits() < shortest || prefix.Bits() > longest {
		return false
	}

	return slices.ContainsFunc(privateNetworks, func(private netip.Prefix) bool {
		return prefix.Bits() >= private.Bits() && private.Contains(prefix.Addr())
	})
}

func checkNetworkConfig(req *CreateClusterRequest) error {
	network := req.KubernetesNetworkConfig
	if network == nil {
		return nil
	}

	if err := oneOf("ipFamily", network.IPFamily, []string{ipFamilyIPv4, ipFamilyIPv6}); err != nil {
		return err
	}

	if network.ServiceIpv4Cidr == "" {
		return nil
	}

	if network.IPFamily == ipFamilyIPv6 {
		return invalid("serviceIpv4Cidr cannot be specified with the ipv6 IP family")
	}

	if !privateIPv4(network.ServiceIpv4Cidr, 12, 24) {
		return invalid("serviceIpv4Cidr must be a block of /12 to /24 within 10.0.0.0/8, 172.16.0.0/12 or 192.168.0.0/16")
	}

	return nil
}

func checkRemoteNetworks(req *CreateClusterRequest) error {
	remote := req.RemoteNetworkConfig
	if remote == nil {
		return nil
	}

	for _, networks := range [][]RemoteNetwork{remote.RemoteNodeNetworks, remote.RemotePodNetworks} {
		if len(networks) > 1 {
			return invalid("At most one remote node network and one remote pod network can be specified")
		}

		for _, network := range networks {
			for _, cidr := range network.Cidrs {
				if !privateIPv4(cidr, 8, 32) {
					return invalid("Remote network CIDR %q must be a private IPv4 block of /8 to /32", cidr)
				}
			}
		}
	}

	return nil
}

func checkOutpost(req *CreateClusterRequest) error {
	outpost := req.OutpostConfig
	if outpost == nil {
		return nil
	}

	if len(outpost.OutpostArns) != 1 || !outpostARNPattern.MatchString(outpost.OutpostArns[0]) {
		return invalid("outpostArns must hold the ARN of one Outpost")
	}

	if outpost.ControlPlaneInstanceType == "" {
		return invalid("controlPlaneInstanceType is required with outpostConfig")
	}

	if placement := outpost.EtcdPlacement; placement != nil {
		return oneOf("etcdPlacement.spreadLevel", placement.SpreadLevel, etcdSpreadLevels)
	}

	return nil
}

func checkEncryption(req *CreateClusterRequest) error {
	if len(req.EncryptionConfig) > 1 {
		return invalid("At most one encryptionConfig can be specified")
	}

	for _, config := range req.EncryptionConfig {
		for _, resource := range config.Resources {
			if resource != "secrets" {
				return invalid("The only encryption resource is secrets")
			}
		}
	}

	return nil
}

// checkClusterEnums checks the members that take one of a few values.
func checkClusterEnums(req *CreateClusterRequest) error {
	if access := req.AccessConfig; access != nil {
		if err := oneOf("authenticationMode", access.AuthenticationMode, authenticationModes); err != nil {
			return err
		}
	}

	if policy := req.UpgradePolicy; policy != nil {
		if err := oneOf("supportType", policy.SupportType, supportTypes); err != nil {
			return err
		}
	}

	if logging := req.Logging; logging != nil {
		for _, setup := range logging.ClusterLogging {
			for _, logType := range setup.Types {
				if err := oneOf("Log type", logType, logTypes); err != nil {
					return err
				}
			}
		}
	}

	if scaling := req.ControlPlaneScalingConfig; scaling != nil {
		if err := oneOf("tier", scaling.Tier, controlPlaneTiers); err != nil {
			return err
		}
	}

	if compute := req.ComputeConfig; compute != nil && compute.NodeRoleArn != "" {
		return checkRoleARN("computeConfig.nodeRoleArn", compute.NodeRoleArn)
	}

	return nil
}

// checkCreateNodegroup checks what a CreateNodegroup request can be checked for
// without looking anything up.
func checkCreateNodegroup(req *CreateNodegroupRequest) error {
	if !nodegroupNamePattern.MatchString(req.NodegroupName) {
		return invalid("Nodegroup name %q must start with a letter or digit, hold only letters, digits, hyphens and underscores, and be at most 63 characters", req.NodegroupName)
	}

	if err := checkRoleARN("nodeRole", req.NodeRole); err != nil {
		return err
	}

	if len(req.Subnets) == 0 {
		return invalid("Subnets are required")
	}

	if err := oneOf("capacityType", req.CapacityType, capacityTypes); err != nil {
		return err
	}

	if err := oneOf("amiType", req.AmiType, amiTypes); err != nil {
		return err
	}

	if len(req.InstanceTypes) > maxInstanceTypes {
		return invalid("At most %d instance types can be specified", maxInstanceTypes)
	}

	checks := []func(*CreateNodegroupRequest) error{
		checkScaling, checkKubernetesLabels, checkUpdateConfig, checkNodeRepair, checkWarmPool, checkLaunchTemplateUse,
	}
	for _, check := range checks {
		if err := check(req); err != nil {
			return err
		}
	}

	return checkTags(req.Tags)
}

func checkScaling(req *CreateNodegroupRequest) error {
	scaling := req.ScalingConfig
	if scaling == nil {
		return nil
	}

	low, high, desired := scaling.MinSize, scaling.MaxSize, scaling.DesiredSize
	if low == nil && high == nil && desired == nil {
		return nil
	}

	if low == nil || high == nil || desired == nil {
		return invalid("scalingConfig takes all of minSize, maxSize and desiredSize or none of them")
	}

	if *low < 0 || *desired < 0 || *high < 1 {
		return invalid("minSize and desiredSize must be at least 0 and maxSize at least 1")
	}

	if *low > *desired || *desired > *high {
		return invalid("desiredSize %d must be between minSize %d and maxSize %d", *desired, *low, *high)
	}

	return nil
}

func checkKubernetesLabels(req *CreateNodegroupRequest) error {
	for key, value := range req.Labels {
		if err := lengthWithin("A label key", key, 1, maxLabel); err != nil {
			return err
		}

		if err := lengthWithin("A label value", value, 1, maxLabel); err != nil {
			return err
		}
	}

	for _, taint := range req.Taints {
		if err := lengthWithin("A taint key", taint.Key, 1, maxLabel); err != nil {
			return err
		}

		if err := lengthWithin("A taint value", taint.Value, 0, maxLabel); err != nil {
			return err
		}

		if err := oneOf("A taint effect", taint.Effect, taintEffects); err != nil {
			return err
		}
	}

	return nil
}

func checkUpdateConfig(req *CreateNodegroupRequest) error {
	update := req.UpdateConfig
	if update == nil {
		return nil
	}

	if update.MaxUnavailable != nil && update.MaxUnavailablePercentage != nil {
		return invalid("Only one of maxUnavailable and maxUnavailablePercentage can be specified")
	}

	if err := checkShare("maxUnavailable", update.MaxUnavailable); err != nil {
		return err
	}

	if err := checkShare("maxUnavailablePercentage", update.MaxUnavailablePercentage); err != nil {
		return err
	}

	return oneOf("updateStrategy", update.UpdateStrategy, updateStrategies)
}

func checkNodeRepair(req *CreateNodegroupRequest) error {
	repair := req.NodeRepairConfig
	if repair == nil {
		return nil
	}

	if (repair.MaxParallelNodesRepairedCount != nil && repair.MaxParallelNodesRepairedPercentage != nil) ||
		(repair.MaxUnhealthyNodeThresholdCount != nil && repair.MaxUnhealthyNodeThresholdPercentage != nil) {
		return invalid("nodeRepairConfig takes a count or a percentage, not both")
	}

	for _, err := range []error{
		atLeast("maxParallelNodesRepairedCount", repair.MaxParallelNodesRepairedCount, 1),
		checkShare("maxParallelNodesRepairedPercentage", repair.MaxParallelNodesRepairedPercentage),
		atLeast("maxUnhealthyNodeThresholdCount", repair.MaxUnhealthyNodeThresholdCount, 1),
		checkShare("maxUnhealthyNodeThresholdPercentage", repair.MaxUnhealthyNodeThresholdPercentage),
	} {
		if err != nil {
			return err
		}
	}

	for _, override := range repair.NodeRepairConfigOverrides {
		if override.MinRepairWaitTimeMins == nil || override.NodeMonitoringCondition == "" ||
			override.NodeUnhealthyReason == "" || override.RepairAction == "" {
			return invalid("A nodeRepairConfigOverrides entry must specify all its values")
		}

		if err := atLeast("minRepairWaitTimeMins", override.MinRepairWaitTimeMins, 1); err != nil {
			return err
		}

		if err := oneOf("repairAction", override.RepairAction, repairActions); err != nil {
			return err
		}
	}

	return nil
}

func checkWarmPool(req *CreateNodegroupRequest) error {
	pool := req.WarmPoolConfig
	if pool == nil {
		return nil
	}

	if err := atLeast("warmPoolConfig.minSize", pool.MinSize, 0); err != nil {
		return err
	}

	return oneOf("poolState", pool.PoolState, warmPoolStates)
}

// checkLaunchTemplateUse checks how a launch template is named and that the
// request leaves to it what it describes.
func checkLaunchTemplateUse(req *CreateNodegroupRequest) error {
	if err := atLeast("diskSize", req.DiskSize, 1); err != nil {
		return err
	}

	template := req.LaunchTemplate
	if template == nil {
		return nil
	}

	if (template.ID == "") == (template.Name == "") {
		return invalid("Specify either the launch template ID or its name")
	}

	if req.DiskSize != nil {
		return invalid("diskSize cannot be specified with a launch template")
	}

	if req.RemoteAccess != nil {
		return invalid("remoteAccess cannot be specified with a launch template")
	}

	return nil
}
