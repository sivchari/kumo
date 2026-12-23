package ec2

import "strings"

// applyInstanceDefaults settles the fields of an instance view that AWS reports
// even when the request left them unset, and the ones derived from the image,
// the instance type and the addresses. The view is a copy, so the stored
// instance keeps what the request set.
func (m *MemoryStorage) applyInstanceDefaults(inst *Instance) {
	info := lookupInstanceType(inst.InstanceType)
	img := lookupImage(inst.ImageID)

	if inst.RootDeviceName == "" {
		inst.RootDeviceName = rootVolumeDefaults(img).device
	}

	inst.Architecture = instanceArchitecture(img, info)

	// Terminating releases the private address, which storage keeps.
	if inst.State.Code == InstanceStateTerminated {
		inst.PrivateIPAddress = ""
	} else {
		inst.PrivateDNSName = privateDNSName(m.region, inst.PrivateIPAddress)
	}

	if inst.PublicIPAddress != "" {
		inst.PublicDNSName = publicDNSName(m.region, inst.PublicIPAddress)
	}

	if inst.ShutdownBehavior == "" {
		inst.ShutdownBehavior = shutdownStop
	}

	if inst.Tenancy == "" {
		inst.Tenancy = tenancyDefault
	}

	inst.Metadata = inst.Metadata.resolved()

	if info == nil {
		return
	}

	// An instance type that is EBS optimized by default cannot run without it.
	if info.EbsOptimizedSupport == supportDefault {
		inst.EbsOptimized = true
	}

	if inst.CPUCoreCount == 0 {
		inst.CPUCoreCount = info.DefaultCores
		inst.CPUThreadsPerCore = info.DefaultThreads
	}

	switch {
	case !info.BurstablePerformanceSupported:
		inst.CPUCredits = ""
	case inst.CPUCredits == "":
		inst.CPUCredits = defaultCPUCredits(inst.InstanceType)
	}
}

// instanceArchitecture is the architecture of an instance: its image's, else
// the first architecture its type runs.
func instanceArchitecture(img *imageInfo, info *InstanceTypeInfo) string {
	if img != nil {
		return img.Architecture
	}

	if info != nil {
		for _, a := range info.Architectures {
			if a != archI386 {
				return a
			}
		}
	}

	return archX86
}

// instanceSriovSupport is the SR-IOV network support its image declares.
func instanceSriovSupport(inst *Instance) string {
	if img := lookupImage(inst.ImageID); img != nil {
		return img.SriovNetSupport
	}

	return ""
}

// instanceEnaSupport reports whether the instance's type supports the Elastic
// Network Adapter. An instance type kumo does not describe is assumed to.
func instanceEnaSupport(inst *Instance) bool {
	info := lookupInstanceType(inst.InstanceType)

	return info == nil || info.EnaSupport != supportUnsupported
}

// publicDNSName returns the public DNS hostname AWS derives from a public
// IPv4 address.
func publicDNSName(region, ip string) string {
	host := "ec2-" + strings.ReplaceAll(ip, ".", "-")

	if region == defaultRegion {
		return host + ".compute-1.amazonaws.com"
	}

	return host + "." + region + ".compute.amazonaws.com"
}
