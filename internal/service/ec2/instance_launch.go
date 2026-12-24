package ec2

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// Settings of a new instance that the request leaves unset.
const (
	shutdownStop      = "stop"
	shutdownTerminate = "terminate"

	tenancyDefault   = "default"
	tenancyDedicated = "dedicated"
	tenancyHost      = "host"

	cpuCreditsStandard  = "standard"
	cpuCreditsUnlimited = "unlimited"

	metadataTokensOptional   = "optional"
	metadataTokensRequired   = "required"
	metadataEndpointEnabled  = "enabled"
	metadataEndpointDisabled = "disabled"
	metadataFeatureDisabled  = "disabled"
	metadataFeatureEnabled   = "enabled"
	metadataStateApplied     = "applied"
	metadataStatePending     = "pending"

	// The hop limit AWS accepts for the instance metadata response.
	defaultMetadataHopLimit = 1
	minMetadataHopLimit     = 1
	maxMetadataHopLimit     = 64

	monitoringDisabled  = "disabled"
	monitoringEnabled   = "enabled"
	monitoringPending   = "pending"
	monitoringDisabling = "disabling"

	// maxUserDataBytes is the size AWS limits the decoded user data to.
	maxUserDataBytes = 16384

	// paramMarketType asks for a purchasing option, and instanceLifecycleSpot
	// is how an instance bought on the Spot market reports it.
	paramMarketType       = "InstanceMarketOptions.MarketType"
	instanceLifecycleSpot = usageClassSpot

	// What AWS reports for the options kumo does not let a request change.
	autoRecoveryDefault     = "default"
	hostnameTypeIPName      = "ip-name"
	capacityReservationOpen = "open"

	// instanceProfileIDLength is the number of characters of an instance
	// profile ID after its AIPA prefix.
	instanceProfileIDLength = 17

	// defaultRootDevice and defaultRootVolumeSize are the root volume of an
	// image kumo does not know.
	defaultRootDevice     = deviceXvda
	defaultRootVolumeSize = 8

	errCodeInvalidBlockDeviceMapping = "InvalidBlockDeviceMapping"
)

// InstanceMetadata is the instance metadata service configuration of an
// instance. The zero value of each field stands for the AWS default.
type InstanceMetadata struct {
	HTTPTokens           string
	HTTPPutResponseHops  int
	HTTPEndpoint         string
	HTTPProtocolIPv6     string
	InstanceMetadataTags string
}

// resolved returns the metadata options with the AWS default in place of each
// unset field.
func (m InstanceMetadata) resolved() InstanceMetadata {
	if m.HTTPTokens == "" {
		m.HTTPTokens = metadataTokensOptional
	}

	if m.HTTPPutResponseHops == 0 {
		m.HTTPPutResponseHops = defaultMetadataHopLimit
	}

	if m.HTTPEndpoint == "" {
		m.HTTPEndpoint = metadataEndpointEnabled
	}

	if m.HTTPProtocolIPv6 == "" {
		m.HTTPProtocolIPv6 = metadataFeatureDisabled
	}

	if m.InstanceMetadataTags == "" {
		m.InstanceMetadataTags = metadataFeatureDisabled
	}

	return m
}

// validate rejects a value AWS does not accept for a metadata option.
func (m InstanceMetadata) validate() error {
	checks := []struct {
		name, value string
		allowed     []string
	}{
		{"HttpTokens", m.HTTPTokens, []string{metadataTokensOptional, metadataTokensRequired}},
		{"HttpEndpoint", m.HTTPEndpoint, []string{metadataEndpointEnabled, metadataEndpointDisabled}},
		{"HttpProtocolIpv6", m.HTTPProtocolIPv6, []string{metadataFeatureEnabled, metadataFeatureDisabled}},
		{"InstanceMetadataTags", m.InstanceMetadataTags, []string{metadataFeatureEnabled, metadataFeatureDisabled}},
	}

	for _, c := range checks {
		if c.value != "" && !containsString(c.allowed, c.value) {
			return invalidValue(c.name, c.value)
		}
	}

	if m.HTTPPutResponseHops != 0 && (m.HTTPPutResponseHops < minMetadataHopLimit || m.HTTPPutResponseHops > maxMetadataHopLimit) {
		return hopLimitError(m.HTTPPutResponseHops)
	}

	return nil
}

// invalidValue is the error for a parameter whose value AWS does not accept.
func invalidValue(name, value string) error {
	return &Error{
		Code:    errInvalidParameter,
		Message: fmt.Sprintf("Invalid value '%s' for %s.", value, name),
	}
}

// BlockDeviceSpec is one BlockDeviceMapping of a launch request.
type BlockDeviceSpec struct {
	DeviceName string
	// NoDevice suppresses a device of the image.
	NoDevice bool
	// VirtualName names an instance store volume, which kumo does not model.
	VirtualName string
	// HasEbs is set when the mapping carries an Ebs member.
	HasEbs bool
	Ebs    EbsBlockDeviceSpec
}

// EbsBlockDeviceSpec is the EBS volume of a BlockDeviceSpec. A nil pointer
// means the request did not set the parameter.
type EbsBlockDeviceSpec struct {
	VolumeSize          *int
	VolumeType          string
	Iops                *int
	Throughput          *int
	Encrypted           *bool
	KmsKeyID            string
	SnapshotID          string
	DeleteOnTermination *bool
}

// LaunchNetwork is the primary network interface a launch request specifies in
// NetworkInterface.N, which AWS accepts in place of the instance-level subnet,
// security groups and private address.
type LaunchNetwork struct {
	SubnetID         string
	SecurityGroupIDs []string
	PrivateIP        string
	// AssociatePublicIP is nil when the request leaves it to the subnet.
	AssociatePublicIP *bool
}

// LaunchSettings are the RunInstances parameters beyond the ones the JSON
// conversion of the Query form carries. The handler reads them from the form.
type LaunchSettings struct {
	ClientToken           string
	UserData              string
	DisableAPITermination bool
	DisableAPIStop        bool
	EbsOptimized          bool
	Monitoring            bool
	HibernationConfigured bool
	EnclaveEnabled        bool
	ShutdownBehavior      string
	CPUCredits            string
	CPUCoreCount          int
	CPUThreadsPerCore     int
	Tenancy               string
	IamInstanceProfileARN string
	Metadata              InstanceMetadata
	BlockDevices          []BlockDeviceSpec
	Network               LaunchNetwork
	// Spot asks for Spot Instances. It is omitted when unset so that the digest
	// of an On-Demand launch does not change.
	Spot bool `json:"spot,omitempty"`
	// Tags are the tags of the instances, VolumeTags those of their volumes.
	Tags       []Tag
	VolumeTags []Tag
}

// indexedGroups collects the members of the "<prefix>.N.<field>" entries of a
// form, ordered by N. Each member maps the remainder of the key to its value.
func indexedGroups(form url.Values, prefix string) []map[string]string {
	byIndex := make(map[int]map[string]string)

	for key, values := range form {
		rest, ok := strings.CutPrefix(key, prefix+".")
		if !ok || len(values) == 0 {
			continue
		}

		idx, field, ok := strings.Cut(rest, ".")
		if !ok {
			continue
		}

		n, err := strconv.Atoi(idx)
		if err != nil {
			continue
		}

		if byIndex[n] == nil {
			byIndex[n] = make(map[string]string)
		}

		byIndex[n][field] = values[0]
	}

	indexes := make([]int, 0, len(byIndex))
	for n := range byIndex {
		indexes = append(indexes, n)
	}

	sort.Ints(indexes)

	out := make([]map[string]string, 0, len(indexes))
	for _, n := range indexes {
		out = append(out, byIndex[n])
	}

	return out
}

// formFlag reads a boolean form value; an absent one is false.
func formFlag(form url.Values, key string) (bool, error) {
	raw := form.Get(key)
	if raw == "" {
		return false, nil
	}

	b, err := strconv.ParseBool(raw)
	if err != nil {
		return false, invalidValue(strings.SplitN(key, ".", 2)[0], raw)
	}

	return b, nil
}

// formInt reads an integer form value; an absent one is zero.
func formInt(form url.Values, key string) (int, error) {
	raw := form.Get(key)
	if raw == "" {
		return 0, nil
	}

	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, invalidValue(strings.SplitN(key, ".", 2)[0], raw)
	}

	return n, nil
}

// formHopLimit reads the hop limit of the instance metadata response. An
// absent one is zero, which stands for the default; a given one must be in the
// range AWS accepts, so that a literal zero is refused.
func formHopLimit(form url.Values, key string) (int, error) {
	n, err := formInt(form, key)
	if err != nil {
		return 0, err
	}

	if form.Has(key) && (n < minMetadataHopLimit || n > maxMetadataHopLimit) {
		return 0, hopLimitError(n)
	}

	return n, nil
}

// hopLimitError is the error for a hop limit outside the range AWS accepts.
func hopLimitError(n int) error {
	return &Error{
		Code: errInvalidParameter,
		Message: fmt.Sprintf("Invalid value '%d' for HttpPutResponseHopLimit. Must be between %d and %d.",
			n, minMetadataHopLimit, maxMetadataHopLimit),
	}
}

// validateUserData rejects user data that is not base64 or that exceeds the
// size AWS allows.
func validateUserData(userData string) error {
	raw, err := base64.StdEncoding.DecodeString(userData)
	if err != nil {
		return &Error{Code: errInvalidParameter, Message: "Invalid BASE64 encoding of user data."}
	}

	if len(raw) > maxUserDataBytes {
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("User data is limited to %d bytes", maxUserDataBytes),
		}
	}

	return nil
}

// validShutdownBehavior reports whether v is a value of
// InstanceInitiatedShutdownBehavior.
func validShutdownBehavior(v string) bool {
	return v == shutdownStop || v == shutdownTerminate
}

// parseLaunchSettings reads the launch parameters of a RunInstances form.
func parseLaunchSettings(form url.Values) (*LaunchSettings, error) {
	// ClientToken is read from the form because the JSON conversion of a
	// request turns a token of digits into a number.
	s := &LaunchSettings{
		ClientToken:      form.Get("ClientToken"),
		UserData:         form.Get("UserData"),
		Spot:             form.Get(paramMarketType) == instanceLifecycleSpot,
		ShutdownBehavior: form.Get("InstanceInitiatedShutdownBehavior"),
		CPUCredits:       form.Get("CreditSpecification.CpuCredits"),
		Tenancy:          form.Get("Placement.Tenancy"),
		Tags:             parseTagSpecificationsForResourceType(form, "instance"),
		VolumeTags:       parseTagSpecificationsForResourceType(form, "volume"),
	}

	flags := []struct {
		dst *bool
		key string
	}{
		{&s.DisableAPITermination, "DisableApiTermination"},
		{&s.DisableAPIStop, "DisableApiStop"},
		{&s.EbsOptimized, "EbsOptimized"},
		{&s.Monitoring, "Monitoring.Enabled"},
		{&s.HibernationConfigured, "HibernationOptions.Configured"},
		{&s.EnclaveEnabled, "EnclaveOptions.Enabled"},
	}

	for _, f := range flags {
		v, err := formFlag(form, f.key)
		if err != nil {
			return nil, err
		}

		*f.dst = v
	}

	if err := parseLaunchOptions(form, s); err != nil {
		return nil, err
	}

	devices, err := parseBlockDeviceMappings(form)
	if err != nil {
		return nil, err
	}

	s.BlockDevices = devices

	if s.Network, err = parseLaunchNetwork(form); err != nil {
		return nil, err
	}

	if arn := form.Get("IamInstanceProfile.Arn"); arn != "" {
		s.IamInstanceProfileARN = arn
	} else if name := form.Get("IamInstanceProfile.Name"); name != "" {
		s.IamInstanceProfileARN = instanceProfileARN(name)
	}

	return s, nil
}

// parseLaunchOptions reads and checks the option parameters of a launch.
func parseLaunchOptions(form url.Values, s *LaunchSettings) error {
	if s.UserData != "" {
		if err := validateUserData(s.UserData); err != nil {
			return err
		}
	}

	if s.ShutdownBehavior != "" && !validShutdownBehavior(s.ShutdownBehavior) {
		return invalidValue("InstanceInitiatedShutdownBehavior", s.ShutdownBehavior)
	}

	if s.CPUCredits != "" && s.CPUCredits != cpuCreditsStandard && s.CPUCredits != cpuCreditsUnlimited {
		return invalidValue("CpuCredits", s.CPUCredits)
	}

	if s.Tenancy != "" && s.Tenancy != tenancyDefault && s.Tenancy != tenancyDedicated && s.Tenancy != tenancyHost {
		return invalidValue("Placement.Tenancy", s.Tenancy)
	}

	var err error

	if s.CPUCoreCount, err = formInt(form, "CpuOptions.CoreCount"); err != nil {
		return err
	}

	if s.CPUThreadsPerCore, err = formInt(form, "CpuOptions.ThreadsPerCore"); err != nil {
		return err
	}

	hops, err := formHopLimit(form, "MetadataOptions.HttpPutResponseHopLimit")
	if err != nil {
		return err
	}

	s.Metadata = InstanceMetadata{
		HTTPTokens:           form.Get("MetadataOptions.HttpTokens"),
		HTTPPutResponseHops:  hops,
		HTTPEndpoint:         form.Get("MetadataOptions.HttpEndpoint"),
		HTTPProtocolIPv6:     form.Get("MetadataOptions.HttpProtocolIpv6"),
		InstanceMetadataTags: form.Get("MetadataOptions.InstanceMetadataTags"),
	}

	return s.Metadata.validate()
}

// checkInterfaceFields refuses the fields of a network interface that ask for
// what kumo's instances cannot have: an existing interface, IPv6 addresses and
// a type other than the default.
func checkInterfaceFields(name string, g map[string]string) error {
	// The value of each field that asks for nothing beyond the default.
	defaults := []struct{ field, value string }{
		{"NetworkInterfaceId", ""},
		{"Ipv6AddressCount", "0"},
		{"Ipv6Addresses.1.Ipv6Address", ""},
		{"InterfaceType", "interface"},
	}

	for _, d := range defaults {
		if v, ok := g[d.field]; ok && (d.value == "" || v != d.value) {
			return unsupportedParameter(name + "." + d.field)
		}
	}

	return nil
}

// parseLaunchNetwork reads the primary network interface of the
// NetworkInterface.N parameters. An interface that is not the primary one is
// refused rather than ignored, as is what checkInterfaceFields refuses.
func parseLaunchNetwork(form url.Values) (LaunchNetwork, error) {
	var n LaunchNetwork

	for i, g := range indexedGroups(form, "NetworkInterface") {
		name := fmt.Sprintf("NetworkInterface.%d", i+1)

		if idx := g["DeviceIndex"]; idx != "0" {
			return n, unsupportedParameter(name + ".DeviceIndex")
		}

		if err := checkInterfaceFields(name, g); err != nil {
			return n, err
		}

		n.SubnetID = g["SubnetId"]
		n.PrivateIP = g["PrivateIpAddress"]
		n.SecurityGroupIDs = groupMembers(g, "SecurityGroupId")

		if raw, ok := g["AssociatePublicIpAddress"]; ok {
			b, err := strconv.ParseBool(raw)
			if err != nil {
				return n, invalidValue(name+".AssociatePublicIpAddress", raw)
			}

			n.AssociatePublicIP = &b
		}
	}

	return n, nil
}

// groupMembers returns the values of the "<prefix>.M" members of a group, in
// order of M.
func groupMembers(g map[string]string, prefix string) []string {
	form := make(url.Values, len(g))
	for k, v := range g {
		form.Set(k, v)
	}

	return parseIndexedListFromForm(form, prefix)
}

// unsupportedParameter is the error for a parameter kumo does not model.
func unsupportedParameter(name string) error {
	return &Error{Code: errInvalidParameter, Message: fmt.Sprintf("The parameter %s is not supported", name)}
}

// mergeLaunchNetwork moves the primary network interface of a request onto the
// instance-level subnet, security groups and private address. AWS refuses a
// request that sets both.
func mergeLaunchNetwork(req *RunInstancesRequest) error {
	n := req.Launch.Network

	if n.SubnetID == "" && len(n.SecurityGroupIDs) == 0 && n.PrivateIP == "" {
		return nil
	}

	switch {
	case n.SubnetID != "" && req.SubnetID != "":
		return &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: "Network interfaces and an instance-level subnet ID may not be specified on the same request",
		}
	case len(n.SecurityGroupIDs) > 0 && (len(req.SecurityGroupIDs) > 0 || len(req.SecurityGroups) > 0):
		return &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: "Network interfaces and an instance-level security groups may not be specified on the same request",
		}
	case n.PrivateIP != "" && req.PrivateIPAddress != "":
		return &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: "Network interfaces and an instance-level private IP address may not be specified on the same request",
		}
	}

	if n.SubnetID != "" {
		req.SubnetID = n.SubnetID
	}

	if len(n.SecurityGroupIDs) > 0 {
		req.SecurityGroupIDs = n.SecurityGroupIDs
	}

	if n.PrivateIP != "" {
		req.PrivateIPAddress = n.PrivateIP
	}

	return nil
}

// parseBlockDeviceMappings reads the BlockDeviceMapping.N parameters.
func parseBlockDeviceMappings(form url.Values) ([]BlockDeviceSpec, error) {
	groups := indexedGroups(form, "BlockDeviceMapping")
	specs := make([]BlockDeviceSpec, 0, len(groups))

	for i, g := range groups {
		spec := BlockDeviceSpec{DeviceName: g["DeviceName"], VirtualName: g["VirtualName"]}

		if _, ok := g["NoDevice"]; ok {
			spec.NoDevice = true
		}

		if spec.DeviceName == "" {
			return nil, &Error{
				Code:    errCodeMissingParameter,
				Message: fmt.Sprintf("The request must contain the parameter BlockDeviceMapping.%d.DeviceName", i+1),
			}
		}

		spec.HasEbs = hasEbsMember(g)

		if spec.HasEbs {
			ebs, err := parseEbsBlockDevice(g)
			if err != nil {
				return nil, err
			}

			spec.Ebs = ebs
		}

		specs = append(specs, spec)
	}

	return specs, nil
}

// hasEbsMember reports whether the mapping carries an Ebs.* member.
func hasEbsMember(g map[string]string) bool {
	for key := range g {
		if strings.HasPrefix(key, "Ebs.") {
			return true
		}
	}

	return false
}

// parseEbsBlockDevice reads the Ebs.* members of a block device mapping.
func parseEbsBlockDevice(g map[string]string) (EbsBlockDeviceSpec, error) {
	ebs := EbsBlockDeviceSpec{
		VolumeType: g["Ebs.VolumeType"],
		KmsKeyID:   g["Ebs.KmsKeyId"],
		SnapshotID: g["Ebs.SnapshotId"],
	}

	ints := []struct {
		dst **int
		key string
	}{
		{&ebs.VolumeSize, "Ebs.VolumeSize"},
		{&ebs.Iops, "Ebs.Iops"},
		{&ebs.Throughput, "Ebs.Throughput"},
	}

	for _, f := range ints {
		raw, ok := g[f.key]
		if !ok {
			continue
		}

		n, err := strconv.Atoi(raw)
		if err != nil {
			return EbsBlockDeviceSpec{}, invalidValue(f.key, raw)
		}

		*f.dst = &n
	}

	bools := []struct {
		dst **bool
		key string
	}{
		{&ebs.Encrypted, "Ebs.Encrypted"},
		{&ebs.DeleteOnTermination, "Ebs.DeleteOnTermination"},
	}

	for _, f := range bools {
		raw, ok := g[f.key]
		if !ok {
			continue
		}

		b, err := strconv.ParseBool(raw)
		if err != nil {
			return EbsBlockDeviceSpec{}, invalidValue(f.key, raw)
		}

		*f.dst = &b
	}

	return ebs, nil
}

// instanceProfileARN is the ARN of the named instance profile.
func instanceProfileARN(name string) string {
	return fmt.Sprintf("arn:aws:iam::%s:instance-profile/%s", service.AccountID(), name)
}
