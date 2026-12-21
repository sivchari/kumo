package ec2

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const (
	// DescribeInstanceTypes pages hold between 5 and 100 instance types.
	minInstanceTypesMaxResults = 5
	maxInstanceTypesMaxResults = 100

	// maxInstanceTypeNames is the number of instance types one request names.
	maxInstanceTypeNames = 100

	errCodeInvalidInstanceType = "InvalidInstanceType"
)

// instanceTypeFilters are the DescribeInstanceTypes filters, each mapped to the
// values an instance type holds for it. A filter kumo holds no data for, such
// as the local instance storage a described type never has, maps to a getter
// that returns nothing, so it matches no instance type.
var instanceTypeFilters = map[string]func(*InstanceTypeInfo) []string{
	"auto-recovery-supported":         func(t *InstanceTypeInfo) []string { return []string{boolString(t.AutoRecoverySupported)} },
	"bare-metal":                      func(t *InstanceTypeInfo) []string { return []string{boolString(t.BareMetal)} },
	"burstable-performance-supported": func(t *InstanceTypeInfo) []string { return []string{boolString(t.BurstablePerformanceSupported)} },
	"current-generation":              func(t *InstanceTypeInfo) []string { return []string{boolString(t.CurrentGeneration)} },
	"dedicated-hosts-supported":       func(t *InstanceTypeInfo) []string { return []string{boolString(t.DedicatedHostsSupported)} },
	"ebs-info.ebs-optimized-support":  func(t *InstanceTypeInfo) []string { return []string{t.EbsOptimizedSupport} },
	"ebs-info.encryption-support":     func(t *InstanceTypeInfo) []string { return []string{t.EbsEncryption} },
	"ebs-info.nvme-support":           func(t *InstanceTypeInfo) []string { return []string{t.EbsNvmeSupport} },
	"ebs-info.ebs-optimized-info.baseline-bandwidth-in-mbps": ebsInfoValue(func(e *EbsOptimizedInfo) string {
		return strconv.Itoa(e.BaselineBandwidthMbps)
	}),
	"ebs-info.ebs-optimized-info.baseline-iops": ebsInfoValue(func(e *EbsOptimizedInfo) string {
		return strconv.Itoa(e.BaselineIops)
	}),
	"ebs-info.ebs-optimized-info.baseline-throughput-in-mbps": ebsInfoValue(func(e *EbsOptimizedInfo) string {
		return formatFloat(e.BaselineThroughputMBps)
	}),
	"ebs-info.ebs-optimized-info.maximum-bandwidth-in-mbps": ebsInfoValue(func(e *EbsOptimizedInfo) string {
		return strconv.Itoa(e.MaximumBandwidthMbps)
	}),
	"ebs-info.ebs-optimized-info.maximum-iops": ebsInfoValue(func(e *EbsOptimizedInfo) string {
		return strconv.Itoa(e.MaximumIops)
	}),
	"ebs-info.ebs-optimized-info.maximum-throughput-in-mbps": ebsInfoValue(func(e *EbsOptimizedInfo) string {
		return formatFloat(e.MaximumThroughputMBps)
	}),
	"free-tier-eligible":         func(t *InstanceTypeInfo) []string { return []string{boolString(t.FreeTierEligible)} },
	"hibernation-supported":      func(t *InstanceTypeInfo) []string { return []string{boolString(t.HibernationSupported)} },
	filterNameHypervisor:         func(t *InstanceTypeInfo) []string { return []string{t.Hypervisor} },
	"instance-storage-supported": func(*InstanceTypeInfo) []string { return []string{valueFalse} },
	"instance-type":              func(t *InstanceTypeInfo) []string { return []string{t.InstanceType} },
	"memory-info.size-in-mib":    func(t *InstanceTypeInfo) []string { return []string{strconv.Itoa(t.MemoryMiB)} },
	"network-info.efa-supported": func(*InstanceTypeInfo) []string { return []string{valueFalse} },
	"network-info.ena-support":   func(t *InstanceTypeInfo) []string { return []string{t.EnaSupport} },
	"network-info.encryption-in-transit-supported": func(t *InstanceTypeInfo) []string {
		return []string{boolString(t.EncryptionInTransit)}
	},
	"network-info.ipv4-addresses-per-interface": func(t *InstanceTypeInfo) []string {
		return []string{strconv.Itoa(t.IPv4PerInterface)}
	},
	"network-info.ipv6-addresses-per-interface": func(t *InstanceTypeInfo) []string {
		return []string{strconv.Itoa(t.IPv6PerInterface)}
	},
	"network-info.ipv6-supported":             func(*InstanceTypeInfo) []string { return []string{valueTrue} },
	"network-info.maximum-network-cards":      func(*InstanceTypeInfo) []string { return []string{"1"} },
	"network-info.maximum-network-interfaces": func(t *InstanceTypeInfo) []string { return []string{strconv.Itoa(t.MaxNetworkIfaces)} },
	"network-info.network-performance":        func(t *InstanceTypeInfo) []string { return []string{t.NetworkPerformance} },
	"nitro-enclaves-support":                  func(t *InstanceTypeInfo) []string { return []string{t.NitroEnclavesSupport} },
	"nitro-tpm-support":                       func(t *InstanceTypeInfo) []string { return []string{t.NitroTPMSupport} },
	"nitro-tpm-info.supported-versions":       func(t *InstanceTypeInfo) []string { return t.NitroTPMVersions },
	"processor-info.supported-architecture":   func(t *InstanceTypeInfo) []string { return t.Architectures },
	"processor-info.sustained-clock-speed-in-ghz": func(t *InstanceTypeInfo) []string {
		return []string{formatFloat(t.ClockSpeedGHz)}
	},
	"supported-boot-mode":           func(t *InstanceTypeInfo) []string { return t.SupportedBootModes },
	"supported-root-device-type":    func(t *InstanceTypeInfo) []string { return t.SupportedRootDeviceTypes },
	"supported-usage-class":         func(t *InstanceTypeInfo) []string { return t.SupportedUsageClasses },
	"supported-virtualization-type": func(t *InstanceTypeInfo) []string { return t.SupportedVirtualizationTypes },
	"vcpu-info.default-cores":       func(t *InstanceTypeInfo) []string { return []string{strconv.Itoa(t.DefaultCores)} },
	"vcpu-info.default-threads-per-core": func(t *InstanceTypeInfo) []string {
		return []string{strconv.Itoa(t.DefaultThreads)}
	},
	"vcpu-info.default-vcpus": func(t *InstanceTypeInfo) []string { return []string{strconv.Itoa(t.DefaultVCPUs)} },
	"vcpu-info.valid-cores":   func(t *InstanceTypeInfo) []string { return intFilterValues(t.ValidCores) },
	"vcpu-info.valid-threads-per-core": func(t *InstanceTypeInfo) []string {
		return intFilterValues(t.ValidThreadsPerCore)
	},
}

// instanceTypeFiltersWithoutData are the filters the API defines for what kumo
// does not describe: local instance storage, EFA, GPUs and the like.
var instanceTypeFiltersWithoutData = []string{
	"ebs-info.attachment-limit-type",
	"ebs-info.maximum-ebs-attachments",
	"instance-storage-info.disk.count",
	"instance-storage-info.disk.size-in-gb",
	"instance-storage-info.disk.type",
	"instance-storage-info.encryption-support",
	"instance-storage-info.nvme-support",
	"instance-storage-info.total-size-in-gb",
	"network-info.bandwidth-weightings",
	"network-info.efa-info.maximum-efa-interfaces",
	"network-info.flexible-ena-queues-support",
	"processor-info.supported-features",
	"reboot-migration-support",
}

// ebsInfoValue builds the getter for an attribute of an instance type's EBS
// optimization, which an instance type that is not EBS optimized lacks.
func ebsInfoValue(get func(*EbsOptimizedInfo) string) func(*InstanceTypeInfo) []string {
	return func(t *InstanceTypeInfo) []string {
		if t.Ebs == nil {
			return nil
		}

		return []string{get(t.Ebs)}
	}
}

// intFilterValues returns each int as a filter value and, for a list of more
// than one, the comma separated list too, as the vcpu-info filters match both.
func intFilterValues(ints []int) []string {
	out := make([]string, 0, len(ints)+1)
	for _, i := range ints {
		out = append(out, strconv.Itoa(i))
	}

	if len(ints) > 1 {
		out = append(out, joinInts(ints))
	}

	return out
}

// selectInstanceTypes returns the described instance types that the request
// names and the filters keep, in name order. A name kumo does not describe
// fails the whole request, as in AWS.
func selectInstanceTypes(names []string, filters map[string][]string) ([]*InstanceTypeInfo, error) {
	if err := validateFilterNames(filters, append(filterNamesOf(instanceTypeFilters), instanceTypeFiltersWithoutData...)...); err != nil {
		return nil, err
	}

	var unknown []string

	for _, name := range names {
		if lookupInstanceType(name) == nil && !slices.Contains(unknown, name) {
			unknown = append(unknown, name)
		}
	}

	if len(unknown) > 0 {
		return nil, &Error{
			Code:    errCodeInvalidInstanceType,
			Message: fmt.Sprintf("The following supplied instance types do not exist: [%s]", strings.Join(unknown, ",")),
		}
	}

	out := make([]*InstanceTypeInfo, 0, len(instanceTypeCatalog))

	for _, t := range instanceTypeCatalog {
		if len(names) > 0 && !slices.Contains(names, t.InstanceType) {
			continue
		}

		if matchFilterValues(filters, func(name string) []string {
			if get, ok := instanceTypeFilters[name]; ok {
				return get(t)
			}

			return nil
		}) {
			out = append(out, t)
		}
	}

	return out, nil
}

// DescribeInstanceTypes handles the DescribeInstanceTypes action. Every
// described instance type is offered in every region, so
// IncludeUnsupportedInRegion changes nothing. DryRun is not supported.
func (s *Service) DescribeInstanceTypes(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	names := parseIndexedListFromForm(r.Form, "InstanceType")

	if len(names) > maxInstanceTypeNames {
		writeError(w, errInvalidParameter,
			fmt.Sprintf("Too many instance types: %d, at most %d are allowed", len(names), maxInstanceTypeNames),
			http.StatusBadRequest)

		return
	}

	page, err := parsePageRequest(r.Form, minInstanceTypesMaxResults, maxInstanceTypesMaxResults)
	if err != nil {
		handleError(w, err)

		return
	}

	types, err := selectInstanceTypes(names, parseFiltersFromForm(r.Form))
	if err != nil {
		handleError(w, err)

		return
	}

	types, next, err := paginate(types, func(t *InstanceTypeInfo) string { return t.InstanceType }, page)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLInstanceTypeInfo, 0, len(types))
	for _, t := range types {
		items = append(items, convertToXMLInstanceType(t))
	}

	writeEC2XMLResponse(w, XMLDescribeInstanceTypesResponse{
		Xmlns:           ec2XMLNS,
		RequestID:       uuid.New().String(),
		InstanceTypeSet: XMLInstanceTypeInfoSet{Items: items},
		NextToken:       next,
	})
}
