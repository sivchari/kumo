package ec2

import (
	"encoding/xml"
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	launchDataParam     = "LaunchTemplateData"
	launchDataItem      = "item"
	launchDataUserData  = "UserData"
	launchDataMappings  = "BlockDeviceMapping"
	launchDataSnapshot  = ".Ebs.SnapshotId"
	errCodeUnknownParam = "UnknownParameter"
)

// launchDataKind is how a member of the launch template data is spelled in a
// request and in a response.
type launchDataKind int

const (
	launchDataString launchDataKind = iota
	launchDataBool
	launchDataInt
	launchDataFloat
	// launchDataObject is "<name>.<member>".
	launchDataObject
	// launchDataList is "<name>.N.<member>".
	launchDataList
	// launchDataStrings is "<name>.N".
	launchDataStrings
)

// launchDataField is one member of RequestLaunchTemplateData.
type launchDataField struct {
	param   string
	element string
	kind    launchDataKind
	// item is the element of each value of a launchDataStrings member.
	item   string
	fields []launchDataField
}

// launchDataSchema is every member of RequestLaunchTemplateData, with the
// element ResponseLaunchTemplateData reports it as. A version keeps the request
// parameters, so whatever a launch does not model is still returned unchanged.
var launchDataSchema = []launchDataField{
	ldList(launchDataMappings, "blockDeviceMappingSet",
		ldString("DeviceName"),
		ldObject("Ebs",
			ldBool("DeleteOnTermination"), ldInt("EbsCardIndex"), ldBool("Encrypted"), ldInt("Iops"),
			ldString("KmsKeyId"), ldString("SnapshotId"), ldInt("Throughput"),
			ldInt("VolumeInitializationRate"), ldInt("VolumeSize"), ldString("VolumeType"),
		),
		ldString("NoDevice"),
		ldString("VirtualName"),
	),
	ldObject("CapacityReservationSpecification",
		ldString("CapacityReservationPreference"),
		ldObject("CapacityReservationTarget",
			ldString("CapacityReservationId"), ldString("CapacityReservationResourceGroupArn")),
	),
	ldObject("CpuOptions",
		ldString("AmdSevSnp"), ldInt("CoreCount"), ldString("NestedVirtualization"), ldInt("ThreadsPerCore")),
	ldObject("CreditSpecification", ldString("CpuCredits")),
	ldBool("DisableApiStop"),
	ldBool("DisableApiTermination"),
	ldBool("EbsOptimized"),
	ldList("ElasticGpuSpecification", "elasticGpuSpecificationSet", ldString("Type")),
	ldList("ElasticInferenceAccelerator", "elasticInferenceAcceleratorSet", ldInt("Count"), ldString("Type")),
	ldObject("EnclaveOptions", ldBool("Enabled")),
	ldObject("HibernationOptions", ldBool("Configured")),
	ldObject("IamInstanceProfile", ldString("Arn"), ldString("Name")),
	ldString("ImageId"),
	ldString("InstanceInitiatedShutdownBehavior"),
	ldObject("InstanceMarketOptions",
		ldString("MarketType"),
		ldObject("SpotOptions",
			ldInt("BlockDurationMinutes"), ldString("InstanceInterruptionBehavior"), ldString("MaxPrice"),
			ldString("SpotInstanceType"), ldString("ValidUntil"),
		),
	),
	ldObject("InstanceRequirements", instanceRequirementsFields...),
	ldString("InstanceType"),
	ldString("KernelId"),
	ldString("KeyName"),
	ldList("LicenseSpecification", "licenseSet", ldString("LicenseConfigurationArn")),
	ldObject("MaintenanceOptions", ldString("AutoRecovery")),
	ldObject("MetadataOptions",
		ldString("HttpEndpoint"), ldString("HttpProtocolIpv6"), ldInt("HttpPutResponseHopLimit"),
		ldString("HttpTokens"), ldString("InstanceMetadataTags"),
	),
	ldObject("Monitoring", ldBool("Enabled")),
	ldList("NetworkInterface", "networkInterfaceSet", networkInterfaceFields...),
	ldObject("NetworkPerformanceOptions", ldString("BandwidthWeighting")),
	ldObject("Operator", ldString("Principal")),
	ldObject("Placement",
		ldString("Affinity"), ldString("AvailabilityZone"), ldString("AvailabilityZoneId"), ldString("GroupId"),
		ldString("GroupName"), ldString("HostId"), ldString("HostResourceGroupArn"), ldInt("PartitionNumber"),
		ldString("SpreadDomain"), ldString("Tenancy"),
	),
	ldObject("PrivateDnsNameOptions",
		ldBool("EnableResourceNameDnsAAAARecord"), ldBool("EnableResourceNameDnsARecord"), ldString("HostnameType")),
	ldString("RamDiskId"),
	ldList("SecondaryInterface", "secondaryInterfaceSet",
		ldBool("DeleteOnTermination"), ldInt("DeviceIndex"), ldString("InterfaceType"),
		ldInt("NetworkCardIndex"), ldInt("PrivateIpAddressCount"),
		ldList("PrivateIpAddress", "privateIpAddressesSet", ldString("PrivateIpAddress")),
		ldString("SecondarySubnetId"),
	),
	ldStrings("SecurityGroupId", "securityGroupIdSet", launchDataItem),
	ldStrings("SecurityGroup", "securityGroupSet", launchDataItem),
	ldList("TagSpecification", "tagSpecificationSet",
		ldString("ResourceType"),
		ldList("Tag", "tagSet", ldString("Key"), ldString("Value")),
	),
	ldString(launchDataUserData),
}

var instanceRequirementsFields = []launchDataField{
	ldObject("AcceleratorCount", ldInt("Max"), ldInt("Min")),
	ldStrings("AcceleratorManufacturer", "acceleratorManufacturerSet", launchDataItem),
	ldStrings("AcceleratorName", "acceleratorNameSet", launchDataItem),
	ldObject("AcceleratorTotalMemoryMiB", ldInt("Max"), ldInt("Min")),
	ldStrings("AcceleratorType", "acceleratorTypeSet", launchDataItem),
	ldStrings("AllowedInstanceType", "allowedInstanceTypeSet", launchDataItem),
	ldString("BareMetal"),
	ldObject("BaselineEbsBandwidthMbps", ldInt("Max"), ldInt("Min")),
	ldObject("BaselinePerformanceFactors",
		ldObject("Cpu", ldList("Reference", "referenceSet", ldString("InstanceFamily")))),
	ldString("BurstablePerformance"),
	ldStrings("CpuManufacturer", "cpuManufacturerSet", launchDataItem),
	ldStrings("ExcludedInstanceType", "excludedInstanceTypeSet", launchDataItem),
	ldStrings("InstanceGeneration", "instanceGenerationSet", launchDataItem),
	ldString("LocalStorage"),
	ldStrings("LocalStorageType", "localStorageTypeSet", launchDataItem),
	ldInt("MaxSpotPriceAsPercentageOfOptimalOnDemandPrice"),
	ldObject("MemoryGiBPerVCpu", ldFloat("Max"), ldFloat("Min")),
	ldObject("MemoryMiB", ldInt("Max"), ldInt("Min")),
	ldObject("NetworkBandwidthGbps", ldFloat("Max"), ldFloat("Min")),
	ldObject("NetworkInterfaceCount", ldInt("Max"), ldInt("Min")),
	ldInt("OnDemandMaxPricePercentageOverLowestPrice"),
	ldBool("RequireEncryptionInTransit"),
	ldBool("RequireHibernateSupport"),
	ldInt("SpotMaxPricePercentageOverLowestPrice"),
	ldObject("TotalLocalStorageGB", ldFloat("Max"), ldFloat("Min")),
	ldObject("VCpuCount", ldInt("Max"), ldInt("Min")),
}

var networkInterfaceFields = []launchDataField{
	ldBool("AssociateCarrierIpAddress"),
	ldBool("AssociatePublicIpAddress"),
	ldObject("ConnectionTrackingSpecification",
		ldInt("TcpEstablishedTimeout"), ldInt("UdpStreamTimeout"), ldInt("UdpTimeout")),
	ldBool("DeleteOnTermination"),
	ldString("Description"),
	ldInt("DeviceIndex"),
	ldInt("EnaQueueCount"),
	ldObject("EnaSrdSpecification",
		ldBool("EnaSrdEnabled"), ldObject("EnaSrdUdpSpecification", ldBool("EnaSrdUdpEnabled"))),
	ldStrings("SecurityGroupId", "groupSet", "groupId"),
	ldString("InterfaceType"),
	ldInt("Ipv4PrefixCount"),
	ldList("Ipv4Prefix", "ipv4PrefixSet", ldString("Ipv4Prefix")),
	ldInt("Ipv6AddressCount"),
	ldList("Ipv6Addresses", "ipv6AddressesSet", ldString("Ipv6Address")),
	ldInt("Ipv6PrefixCount"),
	ldList("Ipv6Prefix", "ipv6PrefixSet", ldString("Ipv6Prefix")),
	ldInt("NetworkCardIndex"),
	ldString("NetworkInterfaceId"),
	ldBool("PrimaryIpv6"),
	ldString("PrivateIpAddress"),
	ldList("PrivateIpAddresses", "privateIpAddressesSet", ldBool("Primary"), ldString("PrivateIpAddress")),
	ldInt("SecondaryPrivateIpAddressCount"),
	ldString("SubnetId"),
}

func ldScalar(param string, kind launchDataKind) launchDataField {
	first, size := utf8.DecodeRuneInString(param)

	return launchDataField{param: param, element: string(unicode.ToLower(first)) + param[size:], kind: kind}
}

func ldString(param string) launchDataField { return ldScalar(param, launchDataString) }

func ldBool(param string) launchDataField { return ldScalar(param, launchDataBool) }

func ldInt(param string) launchDataField { return ldScalar(param, launchDataInt) }

func ldFloat(param string) launchDataField { return ldScalar(param, launchDataFloat) }

func ldObject(param string, fields ...launchDataField) launchDataField {
	f := ldScalar(param, launchDataObject)
	f.fields = fields

	return f
}

func ldList(param, element string, fields ...launchDataField) launchDataField {
	return launchDataField{param: param, element: element, kind: launchDataList, fields: fields}
}

func ldStrings(param, element, item string) launchDataField {
	return launchDataField{param: param, element: element, kind: launchDataStrings, item: item}
}

// subValues returns the parameters under "<prefix>." with the prefix removed.
func subValues(values url.Values, prefix string) url.Values {
	out := url.Values{}

	for key, v := range values {
		if rest, ok := strings.CutPrefix(key, prefix+"."); ok && len(v) > 0 {
			out.Set(rest, v[0])
		}
	}

	return out
}

// launchDataKindOf returns the type of the value a parameter path holds, and
// whether RequestLaunchTemplateData defines the path.
func launchDataKindOf(fields []launchDataField, path []string) (launchDataKind, bool) {
	i := slices.IndexFunc(fields, func(f launchDataField) bool { return f.param == path[0] })
	if i < 0 {
		return 0, false
	}

	f, rest := fields[i], path[1:]

	switch f.kind {
	case launchDataString, launchDataBool, launchDataInt, launchDataFloat:
		return f.kind, len(rest) == 0
	case launchDataObject:
		if len(rest) == 0 {
			return 0, false
		}

		return launchDataKindOf(f.fields, rest)
	case launchDataList:
		if len(rest) < 2 || !isListIndex(rest[0]) {
			return 0, false
		}

		return launchDataKindOf(f.fields, rest[1:])
	case launchDataStrings:
		return launchDataString, len(rest) == 1 && isListIndex(rest[0])
	}

	return 0, false
}

func isListIndex(s string) bool {
	n, err := strconv.Atoi(s)

	return err == nil && n > 0
}

// validLaunchDataValue reports whether a response can carry value as kind.
func validLaunchDataValue(kind launchDataKind, value string) bool {
	var err error

	switch kind {
	case launchDataBool:
		return value == valueTrue || value == valueFalse
	case launchDataInt:
		_, err = strconv.ParseInt(value, 10, 64)
	case launchDataFloat:
		var f float64

		// ParseFloat reads "NaN" and "Inf", which are no quantity.
		f, err = strconv.ParseFloat(value, 64)

		return err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case launchDataString, launchDataObject, launchDataList, launchDataStrings:
	}

	return err == nil
}

// validateLaunchData rejects a parameter RequestLaunchTemplateData does not
// define, a value of the wrong type and user data that is not base64.
func validateLaunchData(data url.Values) error {
	for _, key := range slices.Sorted(maps.Keys(data)) {
		name := launchDataParam + "." + key

		kind, ok := launchDataKindOf(launchDataSchema, strings.Split(key, "."))
		if !ok {
			return &Error{Code: errCodeUnknownParam, Message: fmt.Sprintf("The parameter %s is not recognized", name)}
		}

		if !validLaunchDataValue(kind, data.Get(key)) {
			return invalidValue(name, data.Get(key))
		}
	}

	if userData := data.Get(launchDataUserData); userData != "" {
		return validateUserData(userData)
	}

	return nil
}

// inheritLaunchData returns the data of a version based on a source version:
// each top-level parameter the request specifies replaces the one of the
// source, and the source's snapshot IDs are not inherited.
func inheritLaunchData(source, specified url.Values) url.Values {
	replaced := make(map[string]bool, len(specified))

	for key := range specified {
		name, _, _ := strings.Cut(key, ".")
		replaced[name] = true
	}

	out := url.Values{}

	for key, v := range source {
		name, _, _ := strings.Cut(key, ".")
		if replaced[name] || (name == launchDataMappings && strings.HasSuffix(key, launchDataSnapshot)) {
			continue
		}

		out[key] = v
	}

	maps.Copy(out, specified)

	return out
}

// launchDataXML renders stored launch template data as a
// ResponseLaunchTemplateData element.
type launchDataXML struct{ values url.Values }

// MarshalXML implements xml.Marshaler.
func (d launchDataXML) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	return encodeXMLElement(e, start.Name.Local, func() error {
		return encodeLaunchData(e, launchDataSchema, d.values)
	})
}

// encodeXMLElement writes an element whose content body writes.
func encodeXMLElement(e *xml.Encoder, name string, body func() error) error {
	start := xml.StartElement{Name: xml.Name{Local: name}}
	if err := e.EncodeToken(start); err != nil {
		return fmt.Errorf("failed to open %s: %w", name, err)
	}

	if err := body(); err != nil {
		return err
	}

	if err := e.EncodeToken(start.End()); err != nil {
		return fmt.Errorf("failed to close %s: %w", name, err)
	}

	return nil
}

func encodeXMLText(e *xml.Encoder, name, value string) error {
	if err := e.EncodeElement(value, xml.StartElement{Name: xml.Name{Local: name}}); err != nil {
		return fmt.Errorf("failed to encode %s: %w", name, err)
	}

	return nil
}

func encodeLaunchData(e *xml.Encoder, fields []launchDataField, values url.Values) error {
	for i := range fields {
		if err := fields[i].encode(e, values); err != nil {
			return err
		}
	}

	return nil
}

// encode writes the member f of values, or nothing when values does not set it.
func (f *launchDataField) encode(e *xml.Encoder, values url.Values) error {
	switch f.kind {
	case launchDataString, launchDataBool, launchDataInt, launchDataFloat:
		if values.Has(f.param) {
			return encodeXMLText(e, f.element, values.Get(f.param))
		}
	case launchDataObject:
		if sub := subValues(values, f.param); len(sub) > 0 {
			return encodeXMLElement(e, f.element, func() error { return encodeLaunchData(e, f.fields, sub) })
		}
	case launchDataList:
		return f.encodeList(e, indexedGroups(values, f.param))
	case launchDataStrings:
		return f.encodeStrings(e, parseIndexedListFromForm(values, f.param))
	}

	return nil
}

func (f *launchDataField) encodeList(e *xml.Encoder, groups []map[string]string) error {
	if len(groups) == 0 {
		return nil
	}

	return encodeXMLElement(e, f.element, func() error {
		for _, g := range groups {
			body := func() error { return encodeLaunchData(e, f.fields, groupValues(g)) }
			if err := encodeXMLElement(e, launchDataItem, body); err != nil {
				return err
			}
		}

		return nil
	})
}

func (f *launchDataField) encodeStrings(e *xml.Encoder, items []string) error {
	if len(items) == 0 {
		return nil
	}

	return encodeXMLElement(e, f.element, func() error {
		for _, v := range items {
			if err := encodeXMLText(e, f.item, v); err != nil {
				return err
			}
		}

		return nil
	})
}

// groupValues returns an indexed group as parameters.
func groupValues(g map[string]string) url.Values {
	out := make(url.Values, len(g))
	for k, v := range g {
		out.Set(k, v)
	}

	return out
}
