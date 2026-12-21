package ec2

import (
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Values DescribeInstanceTypes reports that more than one instance type shares.
const (
	supportRequired    = "required"
	supportSupported   = "supported"
	supportUnsupported = "unsupported"
	supportDefault     = "default"

	hypervisorNitro = "nitro"

	usageClassOnDemand = "on-demand"
	usageClassSpot     = "spot"

	bootModeLegacyBIOS = "legacy-bios"
	bootModeUEFI       = "uefi"

	placementCluster   = "cluster"
	placementPartition = "partition"
	placementSpread    = "spread"

	archI386 = "i386"

	manufacturerIntel = "Intel"
	manufacturerAMD   = "AMD"
	manufacturerAWS   = "AWS"

	nitroTPMVersion = "2.0"

	// bitsPerByte converts the Mbps of an EBS bandwidth to its MB/s.
	bitsPerByte = 8
)

// The sizes and the network performance the catalog repeats.
const (
	sizeNano    = "nano"
	sizeMicro   = "micro"
	sizeSmall   = "small"
	sizeMedium  = "medium"
	sizeLarge   = "large"
	sizeXLarge  = "xlarge"
	size2XLarge = "2xlarge"
	size4XLarge = "4xlarge"

	netLowToModerate = "Low to Moderate"
	netModerate      = "Moderate"
	netUpTo5         = "Up to 5 Gigabit"
	netUpTo10        = "Up to 10 Gigabit"
	netUpTo125       = "Up to 12.5 Gigabit"
	netUpTo15        = "Up to 15 Gigabit"
)

// InstanceTypeInfo describes one instance type as DescribeInstanceTypes
// reports it.
type InstanceTypeInfo struct {
	InstanceType      string
	CurrentGeneration bool
	FreeTierEligible  bool
	BareMetal         bool
	Hypervisor        string

	SupportedUsageClasses        []string
	SupportedRootDeviceTypes     []string
	SupportedVirtualizationTypes []string
	SupportedBootModes           []string
	PlacementStrategies          []string

	Architectures       []string
	ClockSpeedGHz       float64
	ProcessorMaker      string
	DefaultVCPUs        int
	DefaultCores        int
	DefaultThreads      int
	ValidCores          []int
	ValidThreadsPerCore []int
	MemoryMiB           int

	EbsOptimizedSupport string
	EbsEncryption       string
	EbsNvmeSupport      string
	Ebs                 *EbsOptimizedInfo

	NetworkPerformance  string
	MaxNetworkIfaces    int
	IPv4PerInterface    int
	IPv6PerInterface    int
	EnaSupport          string
	EncryptionInTransit bool

	HibernationSupported          bool
	BurstablePerformanceSupported bool
	DedicatedHostsSupported       bool
	AutoRecoverySupported         bool

	NitroEnclavesSupport string
	NitroTPMSupport      string
	NitroTPMVersions     []string
}

// EbsOptimizedInfo is the EBS bandwidth of an EBS-optimized instance type.
// Throughput is in MB/s and bandwidth in Mbps.
type EbsOptimizedInfo struct {
	BaselineBandwidthMbps  int
	BaselineThroughputMBps float64
	BaselineIops           int
	MaximumBandwidthMbps   int
	MaximumThroughputMBps  float64
	MaximumIops            int
}

// instanceFamily holds what every size of an instance family shares.
type instanceFamily struct {
	name          string
	architectures []string
	maker         string
	clockGHz      float64
	// xen is set for the families that predate the Nitro system.
	xen                 bool
	burstable           bool
	dedicatedHosts      bool
	encryptionInTransit bool
	sizes               []instanceSize
}

// instanceSize is one size of a family. The EBS throughput is derived from the
// bandwidth, which AWS publishes as the throughput times eight.
type instanceSize struct {
	name      string
	vcpus     int
	cores     int
	memoryMiB int
	network   string
	maxENIs   int
	ipsPerENI int
	// ebsMbps and ebsIops are the baseline, ebsMaxMbps and ebsMaxIops the burst.
	ebsMbps, ebsMaxMbps int
	ebsIops, ebsMaxIops int
}

// freeTierTypes are the instance types AWS offers under the free tier.
var freeTierTypes = []string{"t2.micro", "t3.micro"}

var (
	x86      = []string{archX86}
	x86Intel = []string{archI386, archX86}
	arm      = []string{archARM}
)

// instanceFamilies is the subset of the instance types kumo describes: the
// burstable T families and the general purpose, compute and memory optimized
// families that run most workloads, up to 4xlarge. The sizes, the network and
// EBS limits are what AWS publishes for them. A type outside the subset is
// unknown to DescribeInstanceTypes.
var instanceFamilies = []instanceFamily{
	{
		name: "t2", architectures: x86Intel, maker: manufacturerIntel, clockGHz: 3.3, xen: true, burstable: true,
		sizes: []instanceSize{
			{name: sizeNano, vcpus: 1, cores: 1, memoryMiB: 512, network: netLowToModerate, maxENIs: 2, ipsPerENI: 2},
			{name: sizeMicro, vcpus: 1, cores: 1, memoryMiB: 1024, network: netLowToModerate, maxENIs: 2, ipsPerENI: 2},
			{name: sizeSmall, vcpus: 1, cores: 1, memoryMiB: 2048, network: netLowToModerate, maxENIs: 3, ipsPerENI: 4},
			{name: sizeMedium, vcpus: 2, cores: 2, memoryMiB: 4096, network: netLowToModerate, maxENIs: 3, ipsPerENI: 6},
			{name: sizeLarge, vcpus: 2, cores: 2, memoryMiB: 8192, network: netLowToModerate, maxENIs: 3, ipsPerENI: 12},
			{name: sizeXLarge, vcpus: 4, cores: 4, memoryMiB: 16384, network: netModerate, maxENIs: 3, ipsPerENI: 15},
			{name: size2XLarge, vcpus: 8, cores: 8, memoryMiB: 32768, network: netModerate, maxENIs: 3, ipsPerENI: 15},
		},
	},
	{
		name: "t3", architectures: x86, maker: manufacturerIntel, clockGHz: 3.1, burstable: true,
		sizes: []instanceSize{
			{name: sizeNano, vcpus: 2, cores: 1, memoryMiB: 512, network: netUpTo5, maxENIs: 2, ipsPerENI: 2, ebsMbps: 43, ebsMaxMbps: 2085, ebsIops: 250, ebsMaxIops: 11800},
			{name: sizeMicro, vcpus: 2, cores: 1, memoryMiB: 1024, network: netUpTo5, maxENIs: 2, ipsPerENI: 2, ebsMbps: 87, ebsMaxMbps: 2085, ebsIops: 500, ebsMaxIops: 11800},
			{name: sizeSmall, vcpus: 2, cores: 1, memoryMiB: 2048, network: netUpTo5, maxENIs: 3, ipsPerENI: 4, ebsMbps: 174, ebsMaxMbps: 2085, ebsIops: 1000, ebsMaxIops: 11800},
			{name: sizeMedium, vcpus: 2, cores: 1, memoryMiB: 4096, network: netUpTo5, maxENIs: 3, ipsPerENI: 6, ebsMbps: 347, ebsMaxMbps: 2085, ebsIops: 2000, ebsMaxIops: 11800},
			{name: sizeLarge, vcpus: 2, cores: 1, memoryMiB: 8192, network: netUpTo5, maxENIs: 3, ipsPerENI: 12, ebsMbps: 695, ebsMaxMbps: 2780, ebsIops: 4000, ebsMaxIops: 15700},
			{name: sizeXLarge, vcpus: 4, cores: 2, memoryMiB: 16384, network: netUpTo5, maxENIs: 4, ipsPerENI: 15, ebsMbps: 695, ebsMaxMbps: 2780, ebsIops: 4000, ebsMaxIops: 15700},
			{name: size2XLarge, vcpus: 8, cores: 4, memoryMiB: 32768, network: netUpTo5, maxENIs: 4, ipsPerENI: 15, ebsMbps: 695, ebsMaxMbps: 2780, ebsIops: 4000, ebsMaxIops: 15700},
		},
	},
	{
		name: "t3a", architectures: x86, maker: manufacturerAMD, clockGHz: 2.5, burstable: true,
		sizes: []instanceSize{
			{name: sizeNano, vcpus: 2, cores: 1, memoryMiB: 512, network: netUpTo5, maxENIs: 2, ipsPerENI: 2, ebsMbps: 45, ebsMaxMbps: 2085, ebsIops: 250, ebsMaxIops: 11800},
			{name: sizeMicro, vcpus: 2, cores: 1, memoryMiB: 1024, network: netUpTo5, maxENIs: 2, ipsPerENI: 2, ebsMbps: 90, ebsMaxMbps: 2085, ebsIops: 500, ebsMaxIops: 11800},
			{name: sizeSmall, vcpus: 2, cores: 1, memoryMiB: 2048, network: netUpTo5, maxENIs: 2, ipsPerENI: 4, ebsMbps: 175, ebsMaxMbps: 2085, ebsIops: 1000, ebsMaxIops: 11800},
			{name: sizeMedium, vcpus: 2, cores: 1, memoryMiB: 4096, network: netUpTo5, maxENIs: 3, ipsPerENI: 6, ebsMbps: 350, ebsMaxMbps: 2085, ebsIops: 2000, ebsMaxIops: 11800},
			{name: sizeLarge, vcpus: 2, cores: 1, memoryMiB: 8192, network: netUpTo5, maxENIs: 3, ipsPerENI: 12, ebsMbps: 695, ebsMaxMbps: 2780, ebsIops: 4000, ebsMaxIops: 15700},
			{name: sizeXLarge, vcpus: 4, cores: 2, memoryMiB: 16384, network: netUpTo5, maxENIs: 4, ipsPerENI: 15, ebsMbps: 695, ebsMaxMbps: 2780, ebsIops: 4000, ebsMaxIops: 15700},
			{name: size2XLarge, vcpus: 8, cores: 4, memoryMiB: 32768, network: netUpTo5, maxENIs: 4, ipsPerENI: 15, ebsMbps: 695, ebsMaxMbps: 2780, ebsIops: 4000, ebsMaxIops: 15700},
		},
	},
	{
		name: "t4g", architectures: arm, maker: manufacturerAWS, clockGHz: 2.5, burstable: true,
		sizes: []instanceSize{
			{name: sizeNano, vcpus: 2, cores: 2, memoryMiB: 512, network: netUpTo5, maxENIs: 2, ipsPerENI: 2, ebsMbps: 43, ebsMaxMbps: 2085, ebsIops: 250, ebsMaxIops: 11800},
			{name: sizeMicro, vcpus: 2, cores: 2, memoryMiB: 1024, network: netUpTo5, maxENIs: 2, ipsPerENI: 2, ebsMbps: 87, ebsMaxMbps: 2085, ebsIops: 500, ebsMaxIops: 11800},
			{name: sizeSmall, vcpus: 2, cores: 2, memoryMiB: 2048, network: netUpTo5, maxENIs: 3, ipsPerENI: 4, ebsMbps: 174, ebsMaxMbps: 2085, ebsIops: 1000, ebsMaxIops: 11800},
			{name: sizeMedium, vcpus: 2, cores: 2, memoryMiB: 4096, network: netUpTo5, maxENIs: 3, ipsPerENI: 6, ebsMbps: 347, ebsMaxMbps: 2085, ebsIops: 2000, ebsMaxIops: 11800},
			{name: sizeLarge, vcpus: 2, cores: 2, memoryMiB: 8192, network: netUpTo5, maxENIs: 3, ipsPerENI: 12, ebsMbps: 695, ebsMaxMbps: 2780, ebsIops: 4000, ebsMaxIops: 15700},
			{name: sizeXLarge, vcpus: 4, cores: 4, memoryMiB: 16384, network: netUpTo5, maxENIs: 4, ipsPerENI: 15, ebsMbps: 695, ebsMaxMbps: 2780, ebsIops: 4000, ebsMaxIops: 15700},
			{name: size2XLarge, vcpus: 8, cores: 8, memoryMiB: 32768, network: netUpTo5, maxENIs: 4, ipsPerENI: 15, ebsMbps: 695, ebsMaxMbps: 2780, ebsIops: 4000, ebsMaxIops: 15700},
		},
	},
	{
		name: "m5", architectures: x86, maker: manufacturerIntel, clockGHz: 3.1, dedicatedHosts: true,
		sizes: []instanceSize{
			{name: sizeLarge, vcpus: 2, cores: 1, memoryMiB: 8192, network: netUpTo10, maxENIs: 3, ipsPerENI: 10, ebsMbps: 650, ebsMaxMbps: 4750, ebsIops: 3600, ebsMaxIops: 18750},
			{name: sizeXLarge, vcpus: 4, cores: 2, memoryMiB: 16384, network: netUpTo10, maxENIs: 4, ipsPerENI: 15, ebsMbps: 1150, ebsMaxMbps: 4750, ebsIops: 6000, ebsMaxIops: 18750},
			{name: size2XLarge, vcpus: 8, cores: 4, memoryMiB: 32768, network: netUpTo10, maxENIs: 4, ipsPerENI: 15, ebsMbps: 2300, ebsMaxMbps: 4750, ebsIops: 12000, ebsMaxIops: 18750},
			{name: size4XLarge, vcpus: 16, cores: 8, memoryMiB: 65536, network: netUpTo10, maxENIs: 8, ipsPerENI: 30, ebsMbps: 4750, ebsMaxMbps: 4750, ebsIops: 18750, ebsMaxIops: 18750},
		},
	},
	{
		name: "m6i", architectures: x86, maker: manufacturerIntel, clockGHz: 3.5, dedicatedHosts: true, encryptionInTransit: true,
		sizes: []instanceSize{
			{name: sizeLarge, vcpus: 2, cores: 1, memoryMiB: 8192, network: netUpTo125, maxENIs: 3, ipsPerENI: 10, ebsMbps: 650, ebsMaxMbps: 10000, ebsIops: 3600, ebsMaxIops: 40000},
			{name: sizeXLarge, vcpus: 4, cores: 2, memoryMiB: 16384, network: netUpTo125, maxENIs: 4, ipsPerENI: 15, ebsMbps: 1250, ebsMaxMbps: 10000, ebsIops: 6000, ebsMaxIops: 40000},
			{name: size2XLarge, vcpus: 8, cores: 4, memoryMiB: 32768, network: netUpTo125, maxENIs: 4, ipsPerENI: 15, ebsMbps: 2500, ebsMaxMbps: 10000, ebsIops: 12000, ebsMaxIops: 40000},
			{name: size4XLarge, vcpus: 16, cores: 8, memoryMiB: 65536, network: netUpTo125, maxENIs: 8, ipsPerENI: 30, ebsMbps: 5000, ebsMaxMbps: 10000, ebsIops: 20000, ebsMaxIops: 40000},
		},
	},
	{
		name: "m7i", architectures: x86, maker: manufacturerIntel, clockGHz: 3.2, dedicatedHosts: true, encryptionInTransit: true,
		sizes: []instanceSize{
			{name: sizeLarge, vcpus: 2, cores: 1, memoryMiB: 8192, network: netUpTo125, maxENIs: 3, ipsPerENI: 10, ebsMbps: 650, ebsMaxMbps: 10000, ebsIops: 3600, ebsMaxIops: 40000},
			{name: sizeXLarge, vcpus: 4, cores: 2, memoryMiB: 16384, network: netUpTo125, maxENIs: 4, ipsPerENI: 15, ebsMbps: 1250, ebsMaxMbps: 10000, ebsIops: 6000, ebsMaxIops: 40000},
			{name: size2XLarge, vcpus: 8, cores: 4, memoryMiB: 32768, network: netUpTo125, maxENIs: 4, ipsPerENI: 15, ebsMbps: 2500, ebsMaxMbps: 10000, ebsIops: 12000, ebsMaxIops: 40000},
			{name: size4XLarge, vcpus: 16, cores: 8, memoryMiB: 65536, network: netUpTo125, maxENIs: 8, ipsPerENI: 30, ebsMbps: 5000, ebsMaxMbps: 10000, ebsIops: 20000, ebsMaxIops: 40000},
		},
	},
	{
		name: "m6g", architectures: arm, maker: manufacturerAWS, clockGHz: 2.5, dedicatedHosts: true, encryptionInTransit: true,
		sizes: []instanceSize{
			{name: sizeMedium, vcpus: 1, cores: 1, memoryMiB: 4096, network: netUpTo10, maxENIs: 2, ipsPerENI: 4, ebsMbps: 315, ebsMaxMbps: 4750, ebsIops: 2500, ebsMaxIops: 20000},
			{name: sizeLarge, vcpus: 2, cores: 2, memoryMiB: 8192, network: netUpTo10, maxENIs: 3, ipsPerENI: 10, ebsMbps: 630, ebsMaxMbps: 4750, ebsIops: 3600, ebsMaxIops: 20000},
			{name: sizeXLarge, vcpus: 4, cores: 4, memoryMiB: 16384, network: netUpTo10, maxENIs: 4, ipsPerENI: 15, ebsMbps: 1188, ebsMaxMbps: 4750, ebsIops: 6000, ebsMaxIops: 20000},
			{name: size2XLarge, vcpus: 8, cores: 8, memoryMiB: 32768, network: netUpTo10, maxENIs: 4, ipsPerENI: 15, ebsMbps: 2375, ebsMaxMbps: 4750, ebsIops: 12000, ebsMaxIops: 20000},
			{name: size4XLarge, vcpus: 16, cores: 16, memoryMiB: 65536, network: netUpTo10, maxENIs: 8, ipsPerENI: 30, ebsMbps: 4750, ebsMaxMbps: 4750, ebsIops: 20000, ebsMaxIops: 20000},
		},
	},
	{
		name: "c5", architectures: x86, maker: manufacturerIntel, clockGHz: 3.4, dedicatedHosts: true,
		sizes: []instanceSize{
			{name: sizeLarge, vcpus: 2, cores: 1, memoryMiB: 4096, network: netUpTo10, maxENIs: 3, ipsPerENI: 10, ebsMbps: 650, ebsMaxMbps: 4750, ebsIops: 4000, ebsMaxIops: 20000},
			{name: sizeXLarge, vcpus: 4, cores: 2, memoryMiB: 8192, network: netUpTo10, maxENIs: 4, ipsPerENI: 15, ebsMbps: 1150, ebsMaxMbps: 4750, ebsIops: 6000, ebsMaxIops: 20000},
			{name: size2XLarge, vcpus: 8, cores: 4, memoryMiB: 16384, network: netUpTo10, maxENIs: 4, ipsPerENI: 15, ebsMbps: 2300, ebsMaxMbps: 4750, ebsIops: 10000, ebsMaxIops: 20000},
			{name: size4XLarge, vcpus: 16, cores: 8, memoryMiB: 32768, network: netUpTo10, maxENIs: 8, ipsPerENI: 30, ebsMbps: 4750, ebsMaxMbps: 4750, ebsIops: 20000, ebsMaxIops: 20000},
		},
	},
	{
		name: "c6i", architectures: x86, maker: manufacturerIntel, clockGHz: 3.5, dedicatedHosts: true, encryptionInTransit: true,
		sizes: []instanceSize{
			{name: sizeLarge, vcpus: 2, cores: 1, memoryMiB: 4096, network: netUpTo125, maxENIs: 3, ipsPerENI: 10, ebsMbps: 650, ebsMaxMbps: 10000, ebsIops: 3600, ebsMaxIops: 40000},
			{name: sizeXLarge, vcpus: 4, cores: 2, memoryMiB: 8192, network: netUpTo125, maxENIs: 4, ipsPerENI: 15, ebsMbps: 1250, ebsMaxMbps: 10000, ebsIops: 6000, ebsMaxIops: 40000},
			{name: size2XLarge, vcpus: 8, cores: 4, memoryMiB: 16384, network: netUpTo125, maxENIs: 4, ipsPerENI: 15, ebsMbps: 2500, ebsMaxMbps: 10000, ebsIops: 12000, ebsMaxIops: 40000},
			{name: size4XLarge, vcpus: 16, cores: 8, memoryMiB: 32768, network: netUpTo125, maxENIs: 8, ipsPerENI: 30, ebsMbps: 5000, ebsMaxMbps: 10000, ebsIops: 20000, ebsMaxIops: 40000},
		},
	},
	{
		name: "c7g", architectures: arm, maker: manufacturerAWS, clockGHz: 2.6, dedicatedHosts: true, encryptionInTransit: true,
		sizes: []instanceSize{
			{name: sizeMedium, vcpus: 1, cores: 1, memoryMiB: 2048, network: netUpTo125, maxENIs: 2, ipsPerENI: 4, ebsMbps: 315, ebsMaxMbps: 10000, ebsIops: 2500, ebsMaxIops: 40000},
			{name: sizeLarge, vcpus: 2, cores: 2, memoryMiB: 4096, network: netUpTo125, maxENIs: 3, ipsPerENI: 10, ebsMbps: 630, ebsMaxMbps: 10000, ebsIops: 3600, ebsMaxIops: 40000},
			{name: sizeXLarge, vcpus: 4, cores: 4, memoryMiB: 8192, network: netUpTo125, maxENIs: 4, ipsPerENI: 15, ebsMbps: 1250, ebsMaxMbps: 10000, ebsIops: 6000, ebsMaxIops: 40000},
			{name: size2XLarge, vcpus: 8, cores: 8, memoryMiB: 16384, network: netUpTo15, maxENIs: 4, ipsPerENI: 15, ebsMbps: 2500, ebsMaxMbps: 10000, ebsIops: 12000, ebsMaxIops: 40000},
			{name: size4XLarge, vcpus: 16, cores: 16, memoryMiB: 32768, network: netUpTo15, maxENIs: 8, ipsPerENI: 30, ebsMbps: 5000, ebsMaxMbps: 10000, ebsIops: 20000, ebsMaxIops: 40000},
		},
	},
	{
		name: "r5", architectures: x86, maker: manufacturerIntel, clockGHz: 3.1, dedicatedHosts: true,
		sizes: []instanceSize{
			{name: sizeLarge, vcpus: 2, cores: 1, memoryMiB: 16384, network: netUpTo10, maxENIs: 3, ipsPerENI: 10, ebsMbps: 650, ebsMaxMbps: 4750, ebsIops: 3600, ebsMaxIops: 18750},
			{name: sizeXLarge, vcpus: 4, cores: 2, memoryMiB: 32768, network: netUpTo10, maxENIs: 4, ipsPerENI: 15, ebsMbps: 1150, ebsMaxMbps: 4750, ebsIops: 6000, ebsMaxIops: 18750},
			{name: size2XLarge, vcpus: 8, cores: 4, memoryMiB: 65536, network: netUpTo10, maxENIs: 4, ipsPerENI: 15, ebsMbps: 2300, ebsMaxMbps: 4750, ebsIops: 12000, ebsMaxIops: 18750},
			{name: size4XLarge, vcpus: 16, cores: 8, memoryMiB: 131072, network: netUpTo10, maxENIs: 8, ipsPerENI: 30, ebsMbps: 4750, ebsMaxMbps: 4750, ebsIops: 18750, ebsMaxIops: 18750},
		},
	},
	{
		name: "r6i", architectures: x86, maker: manufacturerIntel, clockGHz: 3.5, dedicatedHosts: true, encryptionInTransit: true,
		sizes: []instanceSize{
			{name: sizeLarge, vcpus: 2, cores: 1, memoryMiB: 16384, network: netUpTo125, maxENIs: 3, ipsPerENI: 10, ebsMbps: 650, ebsMaxMbps: 10000, ebsIops: 3600, ebsMaxIops: 40000},
			{name: sizeXLarge, vcpus: 4, cores: 2, memoryMiB: 32768, network: netUpTo125, maxENIs: 4, ipsPerENI: 15, ebsMbps: 1250, ebsMaxMbps: 10000, ebsIops: 6000, ebsMaxIops: 40000},
			{name: size2XLarge, vcpus: 8, cores: 4, memoryMiB: 65536, network: netUpTo125, maxENIs: 4, ipsPerENI: 15, ebsMbps: 2500, ebsMaxMbps: 10000, ebsIops: 12000, ebsMaxIops: 40000},
			{name: size4XLarge, vcpus: 16, cores: 8, memoryMiB: 131072, network: netUpTo125, maxENIs: 8, ipsPerENI: 30, ebsMbps: 5000, ebsMaxMbps: 10000, ebsIops: 20000, ebsMaxIops: 40000},
		},
	},
}

// instanceTypeCatalog holds every described instance type in name order, the
// order DescribeInstanceTypes pages in.
var instanceTypeCatalog = buildInstanceTypeCatalog()

// instanceTypeIndex looks an instance type up by name.
var instanceTypeIndex = indexInstanceTypes(instanceTypeCatalog)

func buildInstanceTypeCatalog() []*InstanceTypeInfo {
	var out []*InstanceTypeInfo

	for i := range instanceFamilies {
		fam := &instanceFamilies[i]

		for j := range fam.sizes {
			out = append(out, fam.describe(&fam.sizes[j]))
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].InstanceType < out[j].InstanceType })

	return out
}

func indexInstanceTypes(types []*InstanceTypeInfo) map[string]*InstanceTypeInfo {
	out := make(map[string]*InstanceTypeInfo, len(types))
	for _, t := range types {
		out[t.InstanceType] = t
	}

	return out
}

// lookupInstanceType returns the described instance type, or nil when kumo
// does not describe it.
func lookupInstanceType(name string) *InstanceTypeInfo {
	return instanceTypeIndex[name]
}

// describe expands one size of the family into its instance type. The Nitro
// instance types differ from the Xen ones in their hypervisor, EBS and network
// adapters, boot modes and CPU options.
func (f *instanceFamily) describe(s *instanceSize) *InstanceTypeInfo {
	name := f.name + "." + s.name

	info := &InstanceTypeInfo{
		InstanceType:                  name,
		CurrentGeneration:             true,
		FreeTierEligible:              slices.Contains(freeTierTypes, name),
		Hypervisor:                    hypervisorXen,
		SupportedUsageClasses:         []string{usageClassOnDemand, usageClassSpot},
		SupportedRootDeviceTypes:      []string{rootDeviceEBS},
		SupportedVirtualizationTypes:  []string{virtualizationHVM},
		SupportedBootModes:            []string{bootModeLegacyBIOS},
		PlacementStrategies:           []string{placementCluster, placementPartition, placementSpread},
		Architectures:                 f.architectures,
		ClockSpeedGHz:                 f.clockGHz,
		ProcessorMaker:                f.maker,
		DefaultVCPUs:                  s.vcpus,
		DefaultCores:                  s.cores,
		DefaultThreads:                s.vcpus / s.cores,
		MemoryMiB:                     s.memoryMiB,
		EbsOptimizedSupport:           supportUnsupported,
		EbsEncryption:                 supportSupported,
		EbsNvmeSupport:                supportUnsupported,
		NetworkPerformance:            s.network,
		MaxNetworkIfaces:              s.maxENIs,
		IPv4PerInterface:              s.ipsPerENI,
		IPv6PerInterface:              s.ipsPerENI,
		EnaSupport:                    supportUnsupported,
		EncryptionInTransit:           f.encryptionInTransit,
		HibernationSupported:          true,
		BurstablePerformanceSupported: f.burstable,
		DedicatedHostsSupported:       f.dedicatedHosts,
		AutoRecoverySupported:         true,
		NitroEnclavesSupport:          supportUnsupported,
		NitroTPMSupport:               supportUnsupported,
	}

	if f.burstable {
		info.PlacementStrategies = []string{placementPartition, placementSpread}
	}

	if f.xen {
		info.ValidCores = intRange(s.cores)
		info.ValidThreadsPerCore = []int{1}

		return info
	}

	f.describeNitro(info, s)

	return info
}

// describeNitro sets what only an instance type on the Nitro system has.
func (f *instanceFamily) describeNitro(info *InstanceTypeInfo, s *instanceSize) {
	x86CPU := slices.Contains(f.architectures, archX86)

	info.Hypervisor = hypervisorNitro
	info.EnaSupport = supportRequired
	info.EbsOptimizedSupport = supportDefault
	info.EbsNvmeSupport = supportRequired
	info.NitroTPMSupport = supportSupported
	info.NitroTPMVersions = []string{nitroTPMVersion}
	info.SupportedBootModes = []string{bootModeUEFI}

	info.Ebs = &EbsOptimizedInfo{
		BaselineBandwidthMbps:  s.ebsMbps,
		BaselineThroughputMBps: float64(s.ebsMbps) / bitsPerByte,
		BaselineIops:           s.ebsIops,
		MaximumBandwidthMbps:   s.ebsMaxMbps,
		MaximumThroughputMBps:  float64(s.ebsMaxMbps) / bitsPerByte,
		MaximumIops:            s.ebsMaxIops,
	}

	// Only an x86 core runs two threads, and the boot mode of a Graviton
	// instance is UEFI alone.
	if x86CPU {
		info.SupportedBootModes = []string{bootModeLegacyBIOS, bootModeUEFI}
		info.ValidCores = intRange(s.cores)
		info.ValidThreadsPerCore = []int{1, 2}
	}

	// Nitro Enclaves need four vCPUs on x86 and two on Graviton, and a T
	// instance cannot run them.
	if !f.burstable && s.vcpus >= enclaveMinVCPUs(x86CPU) {
		info.NitroEnclavesSupport = supportSupported
	}
}

// enclaveMinVCPUs is the smallest instance a Nitro Enclave runs on.
func enclaveMinVCPUs(x86CPU bool) int {
	if x86CPU {
		return 4
	}

	return 2
}

// intRange returns 1 through n.
func intRange(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i + 1
	}

	return out
}

// formatFloat renders a number as AWS filters spell it, with no trailing zeros.
func formatFloat(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// joinInts renders ints as the comma separated list vcpu-info filters match.
func joinInts(ints []int) string {
	parts := make([]string, 0, len(ints))
	for _, i := range ints {
		parts = append(parts, strconv.Itoa(i))
	}

	return strings.Join(parts, ",")
}
