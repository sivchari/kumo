package ec2

import "encoding/xml"

// XMLDescribeInstanceTypesResponse is the XML response for DescribeInstanceTypes.
type XMLDescribeInstanceTypesResponse struct {
	XMLName         xml.Name               `xml:"DescribeInstanceTypesResponse"`
	Xmlns           string                 `xml:"xmlns,attr"`
	RequestID       string                 `xml:"requestId"`
	InstanceTypeSet XMLInstanceTypeInfoSet `xml:"instanceTypeSet"`
	NextToken       string                 `xml:"nextToken,omitempty"`
}

// XMLInstanceTypeInfoSet wraps the instance type members.
type XMLInstanceTypeInfoSet struct {
	Items []XMLInstanceTypeInfo `xml:"item"`
}

// XMLStringSet is a list of strings in the form the EC2 API uses.
type XMLStringSet struct {
	Items []string `xml:"item"`
}

// XMLIntSet is a list of integers in the form the EC2 API uses.
type XMLIntSet struct {
	Items []int `xml:"item"`
}

// XMLInstanceTypeInfo is the description of an instance type.
type XMLInstanceTypeInfo struct {
	InstanceType                  string                `xml:"instanceType"`
	CurrentGeneration             bool                  `xml:"currentGeneration"`
	FreeTierEligible              bool                  `xml:"freeTierEligible"`
	SupportedUsageClasses         XMLStringSet          `xml:"supportedUsageClasses"`
	SupportedRootDeviceTypes      XMLStringSet          `xml:"supportedRootDeviceTypes"`
	SupportedVirtualizationTypes  XMLStringSet          `xml:"supportedVirtualizationTypes"`
	BareMetal                     bool                  `xml:"bareMetal"`
	Hypervisor                    string                `xml:"hypervisor"`
	ProcessorInfo                 XMLProcessorInfo      `xml:"processorInfo"`
	VCPUInfo                      XMLVCPUInfo           `xml:"vCpuInfo"`
	MemoryInfo                    XMLMemoryInfo         `xml:"memoryInfo"`
	InstanceStorageSupported      bool                  `xml:"instanceStorageSupported"`
	EbsInfo                       XMLEbsInfo            `xml:"ebsInfo"`
	NetworkInfo                   XMLNetworkInfo        `xml:"networkInfo"`
	PlacementGroupInfo            XMLPlacementGroupInfo `xml:"placementGroupInfo"`
	HibernationSupported          bool                  `xml:"hibernationSupported"`
	BurstablePerformanceSupported bool                  `xml:"burstablePerformanceSupported"`
	DedicatedHostsSupported       bool                  `xml:"dedicatedHostsSupported"`
	AutoRecoverySupported         bool                  `xml:"autoRecoverySupported"`
	SupportedBootModes            XMLStringSet          `xml:"supportedBootModes"`
	NitroEnclavesSupport          string                `xml:"nitroEnclavesSupport"`
	NitroTPMSupport               string                `xml:"nitroTpmSupport"`
	NitroTPMInfo                  *XMLNitroTPMInfo      `xml:"nitroTpmInfo,omitempty"`
}

// XMLProcessorInfo is the processor of an instance type.
type XMLProcessorInfo struct {
	SupportedArchitectures   XMLStringSet `xml:"supportedArchitectures"`
	SustainedClockSpeedInGhz float64      `xml:"sustainedClockSpeedInGhz"`
	Manufacturer             string       `xml:"manufacturer"`
}

// XMLVCPUInfo is the vCPUs of an instance type.
type XMLVCPUInfo struct {
	DefaultVCPUs          int       `xml:"defaultVCpus"`
	DefaultCores          int       `xml:"defaultCores"`
	DefaultThreadsPerCore int       `xml:"defaultThreadsPerCore"`
	ValidCores            XMLIntSet `xml:"validCores"`
	ValidThreadsPerCore   XMLIntSet `xml:"validThreadsPerCore"`
}

// XMLMemoryInfo is the memory of an instance type.
type XMLMemoryInfo struct {
	SizeInMiB int `xml:"sizeInMiB"`
}

// XMLEbsInfo is the EBS support of an instance type.
type XMLEbsInfo struct {
	EbsOptimizedSupport string               `xml:"ebsOptimizedSupport"`
	EncryptionSupport   string               `xml:"encryptionSupport"`
	EbsOptimizedInfo    *XMLEbsOptimizedInfo `xml:"ebsOptimizedInfo,omitempty"`
	NvmeSupport         string               `xml:"nvmeSupport"`
}

// XMLEbsOptimizedInfo is the EBS bandwidth of an EBS-optimized instance type.
type XMLEbsOptimizedInfo struct {
	BaselineBandwidthInMbps  int     `xml:"baselineBandwidthInMbps"`
	BaselineThroughputInMBps float64 `xml:"baselineThroughputInMBps"`
	BaselineIops             int     `xml:"baselineIops"`
	MaximumBandwidthInMbps   int     `xml:"maximumBandwidthInMbps"`
	MaximumThroughputInMBps  float64 `xml:"maximumThroughputInMBps"`
	MaximumIops              int     `xml:"maximumIops"`
}

// XMLNetworkInfo is the networking of an instance type.
type XMLNetworkInfo struct {
	NetworkPerformance         string            `xml:"networkPerformance"`
	MaximumNetworkInterfaces   int               `xml:"maximumNetworkInterfaces"`
	MaximumNetworkCards        int               `xml:"maximumNetworkCards"`
	DefaultNetworkCardIndex    int               `xml:"defaultNetworkCardIndex"`
	NetworkCards               XMLNetworkCardSet `xml:"networkCards"`
	Ipv4AddressesPerInterface  int               `xml:"ipv4AddressesPerInterface"`
	Ipv6AddressesPerInterface  int               `xml:"ipv6AddressesPerInterface"`
	Ipv6Supported              bool              `xml:"ipv6Supported"`
	EnaSupport                 string            `xml:"enaSupport"`
	EfaSupported               bool              `xml:"efaSupported"`
	EncryptionInTransitSupport bool              `xml:"encryptionInTransitSupported"`
}

// XMLNetworkCardSet wraps the network card members.
type XMLNetworkCardSet struct {
	Items []XMLNetworkCard `xml:"item"`
}

// XMLNetworkCard is a network card of an instance type.
type XMLNetworkCard struct {
	NetworkCardIndex         int    `xml:"networkCardIndex"`
	NetworkPerformance       string `xml:"networkPerformance"`
	MaximumNetworkInterfaces int    `xml:"maximumNetworkInterfaces"`
}

// XMLPlacementGroupInfo is the placement group strategies of an instance type.
type XMLPlacementGroupInfo struct {
	SupportedStrategies XMLStringSet `xml:"supportedStrategies"`
}

// XMLNitroTPMInfo is the NitroTPM support of an instance type.
type XMLNitroTPMInfo struct {
	SupportedVersions XMLStringSet `xml:"supportedVersions"`
}

// convertToXMLInstanceType converts an instance type to its wire form.
func convertToXMLInstanceType(t *InstanceTypeInfo) XMLInstanceTypeInfo {
	out := XMLInstanceTypeInfo{
		InstanceType:                 t.InstanceType,
		CurrentGeneration:            t.CurrentGeneration,
		FreeTierEligible:             t.FreeTierEligible,
		SupportedUsageClasses:        XMLStringSet{Items: t.SupportedUsageClasses},
		SupportedRootDeviceTypes:     XMLStringSet{Items: t.SupportedRootDeviceTypes},
		SupportedVirtualizationTypes: XMLStringSet{Items: t.SupportedVirtualizationTypes},
		BareMetal:                    t.BareMetal,
		Hypervisor:                   t.Hypervisor,
		ProcessorInfo: XMLProcessorInfo{
			SupportedArchitectures:   XMLStringSet{Items: t.Architectures},
			SustainedClockSpeedInGhz: t.ClockSpeedGHz,
			Manufacturer:             t.ProcessorMaker,
		},
		VCPUInfo: XMLVCPUInfo{
			DefaultVCPUs:          t.DefaultVCPUs,
			DefaultCores:          t.DefaultCores,
			DefaultThreadsPerCore: t.DefaultThreads,
			ValidCores:            XMLIntSet{Items: t.ValidCores},
			ValidThreadsPerCore:   XMLIntSet{Items: t.ValidThreadsPerCore},
		},
		MemoryInfo:                    XMLMemoryInfo{SizeInMiB: t.MemoryMiB},
		EbsInfo:                       convertToXMLEbsInfo(t),
		NetworkInfo:                   convertToXMLNetworkInfo(t),
		PlacementGroupInfo:            XMLPlacementGroupInfo{SupportedStrategies: XMLStringSet{Items: t.PlacementStrategies}},
		HibernationSupported:          t.HibernationSupported,
		BurstablePerformanceSupported: t.BurstablePerformanceSupported,
		DedicatedHostsSupported:       t.DedicatedHostsSupported,
		AutoRecoverySupported:         t.AutoRecoverySupported,
		SupportedBootModes:            XMLStringSet{Items: t.SupportedBootModes},
		NitroEnclavesSupport:          t.NitroEnclavesSupport,
		NitroTPMSupport:               t.NitroTPMSupport,
	}

	if len(t.NitroTPMVersions) > 0 {
		out.NitroTPMInfo = &XMLNitroTPMInfo{SupportedVersions: XMLStringSet{Items: t.NitroTPMVersions}}
	}

	return out
}

// convertToXMLEbsInfo converts the EBS support of an instance type to its wire
// form.
func convertToXMLEbsInfo(t *InstanceTypeInfo) XMLEbsInfo {
	out := XMLEbsInfo{
		EbsOptimizedSupport: t.EbsOptimizedSupport,
		EncryptionSupport:   t.EbsEncryption,
		NvmeSupport:         t.EbsNvmeSupport,
	}

	if t.Ebs != nil {
		out.EbsOptimizedInfo = &XMLEbsOptimizedInfo{
			BaselineBandwidthInMbps:  t.Ebs.BaselineBandwidthMbps,
			BaselineThroughputInMBps: t.Ebs.BaselineThroughputMBps,
			BaselineIops:             t.Ebs.BaselineIops,
			MaximumBandwidthInMbps:   t.Ebs.MaximumBandwidthMbps,
			MaximumThroughputInMBps:  t.Ebs.MaximumThroughputMBps,
			MaximumIops:              t.Ebs.MaximumIops,
		}
	}

	return out
}

// convertToXMLNetworkInfo converts the networking of an instance type to its
// wire form. Every described type has one network card.
func convertToXMLNetworkInfo(t *InstanceTypeInfo) XMLNetworkInfo {
	return XMLNetworkInfo{
		NetworkPerformance:       t.NetworkPerformance,
		MaximumNetworkInterfaces: t.MaxNetworkIfaces,
		MaximumNetworkCards:      1,
		NetworkCards: XMLNetworkCardSet{Items: []XMLNetworkCard{{
			NetworkPerformance:       t.NetworkPerformance,
			MaximumNetworkInterfaces: t.MaxNetworkIfaces,
		}}},
		Ipv4AddressesPerInterface:  t.IPv4PerInterface,
		Ipv6AddressesPerInterface:  t.IPv6PerInterface,
		Ipv6Supported:              true,
		EnaSupport:                 t.EnaSupport,
		EncryptionInTransitSupport: t.EncryptionInTransit,
	}
}
