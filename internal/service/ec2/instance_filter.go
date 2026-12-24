package ec2

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// minInstancesMaxResults is the smallest MaxResults of DescribeInstances.
const minInstancesMaxResults = 5

// usageOperationRunInstances is the usage operation of a Linux/UNIX instance.
const usageOperationRunInstances = "RunInstances"

// instanceRecord is what the DescribeInstances filters see of one instance.
type instanceRecord struct {
	inst          *Instance
	reservationID string
	ownerID       string
	zoneID        string
	// address is the Elastic IP address associated with the instance, or nil.
	address *Address
}

// instanceFilters are the DescribeInstances filters an instance of kumo can
// hold a value for, each mapped to those values. The network-interface.*
// entries describe the primary interface, which mirrors the instance.
var instanceFilters = map[string]func(*instanceRecord) []string{
	filterNameArchitecture:     func(r *instanceRecord) []string { return []string{r.inst.Architecture} },
	filterNameAvailabilityZone: instanceZoneValues,
	"availability-zone-id":     func(r *instanceRecord) []string { return nonEmpty(r.zoneID) },

	"block-device-mapping.attach-time": blockDeviceValues(func(b InstanceBlockDeviceMapping) string {
		return formatEC2Time(b.AttachTime)
	}),
	filterNameDeleteOnTermination: blockDeviceValues(func(b InstanceBlockDeviceMapping) string {
		return boolString(b.DeleteOnTermination)
	}),
	filterNameDeviceName:             blockDeviceValues(func(b InstanceBlockDeviceMapping) string { return b.DeviceName }),
	"block-device-mapping.status":    blockDeviceValues(func(b InstanceBlockDeviceMapping) string { return b.Status }),
	"block-device-mapping.volume-id": blockDeviceValues(func(b InstanceBlockDeviceMapping) string { return b.VolumeID }),

	filterNameBootMode: instanceImageValues(func(img *imageInfo) string { return img.BootMode }),
	"capacity-reservation-specification.capacity-reservation-preference": constantValue(capacityReservationOpen),
	"client-token":  func(r *instanceRecord) []string { return nonEmpty(r.inst.ClientToken) },
	"dns-name":      instancePublicDNSValues,
	"ebs-optimized": func(r *instanceRecord) []string { return []string{boolString(r.inst.EbsOptimized)} },
	filterNameEnaSupport: func(r *instanceRecord) []string {
		return []string{boolString(instanceEnaSupport(r.inst))}
	},
	"enclave-options.enabled": func(r *instanceRecord) []string {
		return []string{boolString(r.inst.EnclaveEnabled)}
	},
	"hibernation-options.configured": func(r *instanceRecord) []string {
		return []string{boolString(r.inst.HibernationConfigured)}
	},
	filterNameHypervisor:       constantValue(hypervisorXen),
	"iam-instance-profile.arn": func(r *instanceRecord) []string { return nonEmpty(r.inst.IamInstanceProfileARN) },
	"iam-instance-profile.id": func(r *instanceRecord) []string {
		if r.inst.IamInstanceProfileARN == "" {
			return nil
		}

		return []string{instanceProfileID(r.inst.IamInstanceProfileARN)}
	},
	"instance-lifecycle": func(r *instanceRecord) []string { return nonEmpty(r.inst.Lifecycle) },
	// Only the AWS SDK for Java documents the filter by name.
	"iam-instance-profile.name": instanceProfileNameValues,
	filterNameImageID:           func(r *instanceRecord) []string { return []string{r.inst.ImageID} },
	"instance-id":               func(r *instanceRecord) []string { return []string{r.inst.InstanceID} },
	"instance-state-code": func(r *instanceRecord) []string {
		return []string{strconv.Itoa(r.inst.State.Code)}
	},
	"instance-state-name": func(r *instanceRecord) []string { return []string{r.inst.State.Name} },
	"instance-type":       func(r *instanceRecord) []string { return []string{r.inst.InstanceType} },
	"instance.group-id":   instanceGroupIDValues,
	"instance.group-name": instanceGroupNameValues,
	"ip-address":          instancePublicIPValues,
	"key-name":            func(r *instanceRecord) []string { return nonEmpty(r.inst.KeyName) },
	"launch-index":        func(r *instanceRecord) []string { return []string{strconv.Itoa(r.inst.LaunchIndex)} },
	"launch-time":         func(r *instanceRecord) []string { return []string{formatEC2Time(r.inst.LaunchTime)} },

	"maintenance-options.auto-recovery":   constantValue(autoRecoveryDefault),
	"metadata-options.http-endpoint":      func(r *instanceRecord) []string { return []string{r.inst.Metadata.HTTPEndpoint} },
	"metadata-options.http-protocol-ipv6": func(r *instanceRecord) []string { return []string{r.inst.Metadata.HTTPProtocolIPv6} },
	"metadata-options.http-put-response-hop-limit": func(r *instanceRecord) []string {
		return []string{strconv.Itoa(r.inst.Metadata.HTTPPutResponseHops)}
	},
	"metadata-options.http-tokens": func(r *instanceRecord) []string { return []string{r.inst.Metadata.HTTPTokens} },
	"metadata-options.instance-metadata-tags": func(r *instanceRecord) []string {
		return []string{r.inst.Metadata.InstanceMetadataTags}
	},
	"metadata-options.state": constantValue(metadataStateApplied),
	"monitoring-state":       func(r *instanceRecord) []string { return []string{monitoringState(r.inst)} },

	"network-interface.addresses.association.allocation-id":   instanceAllocationValues,
	"network-interface.addresses.association.association-id":  instanceAssociationValues,
	"network-interface.addresses.association.public-dns-name": instancePublicDNSValues,
	"network-interface.addresses.association.public-ip":       instancePublicIPValues,
	"network-interface.addresses.private-dns-name":            instancePrivateDNSValues,
	"network-interface.addresses.private-ip-address":          instancePrivateIPValues,
	"network-interface.association.allocation-id":             instanceAllocationValues,
	"network-interface.association.association-id":            instanceAssociationValues,
	"network-interface.association.public-dns-name":           instancePublicDNSValues,
	"network-interface.association.public-ip":                 instancePublicIPValues,
	"network-interface.availability-zone":                     instanceZoneValues,
	"network-interface.group-id":                              instanceGroupIDValues,
	"network-interface.group-name":                            instanceGroupNameValues,
	"network-interface.private-dns-name":                      instancePrivateDNSValues,
	"network-interface.private-ip-address":                    instancePrivateIPValues,
	"network-interface.public-dns-name":                       instancePublicDNSValues,
	"network-interface.source-dest-check":                     instanceSourceDestValues,
	"network-interface.subnet-id":                             instanceSubnetValues,
	"network-interface.vpc-id":                                instanceVPCValues,

	filterNameOwnerID:                        func(r *instanceRecord) []string { return []string{r.ownerID} },
	"platform-details":                       instanceImageValues(func(img *imageInfo) string { return img.PlatformDetails }),
	"private-dns-name":                       instancePrivateDNSValues,
	"private-dns-name-options.hostname-type": constantValue(hostnameTypeIPName),
	filterNamePrivateIPAddress:               instancePrivateIPValues,
	"reservation-id":                         func(r *instanceRecord) []string { return []string{r.reservationID} },
	filterNameRootDeviceName:                 func(r *instanceRecord) []string { return []string{r.inst.RootDeviceName} },
	filterNameRootDeviceType:                 constantValue(rootDeviceEBS),
	"source-dest-check":                      instanceSourceDestValues,
	"subnet-id":                              instanceSubnetValues,
	"tenancy":                                func(r *instanceRecord) []string { return []string{r.inst.Tenancy} },
	"usage-operation": func(r *instanceRecord) []string {
		if img := lookupImage(r.inst.ImageID); img != nil && img.PlatformDetails == platformLinux {
			return []string{usageOperationRunInstances}
		}

		return nil
	},
	filterNameVirtualizationType: constantValue(virtualizationHVM),
	filterNameVPCID:              instanceVPCValues,
}

// unheldInstanceFilters are the other documented DescribeInstances filters.
// They name attributes no instance of kumo has, or that kumo does not record,
// so they are accepted and match nothing.
var unheldInstanceFilters = []string{
	"affinity",
	"capacity-reservation-id",
	"capacity-reservation-specification.capacity-reservation-target.capacity-reservation-id",
	"capacity-reservation-specification.capacity-reservation-target.capacity-reservation-resource-group-arn",
	"current-instance-boot-mode",
	// Earlier API references document "group-id" and "group-name" for
	// EC2-Classic instances only, of which there are none.
	filterNameGroupID,
	filterNameGroupName,
	"host-id",
	"ipv6-address",
	"kernel-id",
	"metadata-options.http-protocol-ipv4",
	"network-interface.addresses.association.carrier-ip",
	"network-interface.addresses.association.customer-owned-ip",
	"network-interface.addresses.association.ip-owner-id",
	"network-interface.addresses.primary",
	"network-interface.association.carrier-ip",
	"network-interface.association.customer-owned-ip",
	"network-interface.association.ip-owner-id",
	"network-interface.attachment.attach-time",
	"network-interface.attachment.attachment-id",
	"network-interface.attachment.delete-on-termination",
	"network-interface.attachment.device-index",
	"network-interface.attachment.instance-id",
	"network-interface.attachment.instance-owner-id",
	"network-interface.attachment.network-card-index",
	"network-interface.attachment.status",
	"network-interface.deny-all-igw-traffic",
	"network-interface.description",
	"network-interface.ipv4-prefixes.ipv4-prefix",
	"network-interface.ipv6-address",
	"network-interface.ipv6-addresses.ipv6-address",
	"network-interface.ipv6-addresses.is-primary-ipv6",
	"network-interface.ipv6-native",
	"network-interface.ipv6-prefixes.ipv6-prefix",
	"network-interface.mac-address",
	"network-interface.network-interface-id",
	"network-interface.operator.managed",
	"network-interface.operator.principal",
	"network-interface.outpost-arn",
	"network-interface.owner-id",
	"network-interface.requester-id",
	"network-interface.requester-managed",
	"network-interface.status",
	"network-interface.tag-key",
	"network-interface.tag-value",
	"network-performance-options.bandwidth-weighting",
	"operator.managed",
	"operator.principal",
	"outpost-arn",
	"placement-group-name",
	"placement-partition-number",
	"platform",
	"private-dns-name-options.enable-resource-name-dns-a-record",
	"private-dns-name-options.enable-resource-name-dns-aaaa-record",
	"product-code",
	"product-code.type",
	"ramdisk-id",
	"reason",
	"requester-id",
	"spot-instance-request-id",
	"state-reason-code",
	"state-reason-message",
	"tpm-support",
	"usage-operation-update-time",
}

// constantValue is the getter of a filter on an attribute every instance of
// kumo reports alike.
func constantValue(value string) func(*instanceRecord) []string {
	return func(*instanceRecord) []string { return []string{value} }
}

// blockDeviceValues builds the filter getter for an attribute of an instance's
// block device mappings.
func blockDeviceValues(get func(InstanceBlockDeviceMapping) string) func(*instanceRecord) []string {
	return func(r *instanceRecord) []string {
		out := make([]string, 0, len(r.inst.BlockDeviceMappings))
		for _, b := range r.inst.BlockDeviceMappings {
			out = append(out, get(b))
		}

		return out
	}
}

// instanceImageValues builds the filter getter for an attribute of the
// instance's image, which only a catalog image has.
func instanceImageValues(get func(*imageInfo) string) func(*instanceRecord) []string {
	return func(r *instanceRecord) []string {
		img := lookupImage(r.inst.ImageID)
		if img == nil {
			return nil
		}

		return nonEmpty(get(img))
	}
}

func instanceProfileNameValues(r *instanceRecord) []string {
	arn := r.inst.IamInstanceProfileARN

	// The name is the last element of the ARN, after any path.
	return nonEmpty(arn[strings.LastIndex(arn, "/")+1:])
}

func instanceZoneValues(r *instanceRecord) []string { return []string{r.inst.AvailabilityZone} }

func instancePrivateIPValues(r *instanceRecord) []string { return nonEmpty(r.inst.PrivateIPAddress) }

func instancePrivateDNSValues(r *instanceRecord) []string { return nonEmpty(r.inst.PrivateDNSName) }

func instancePublicIPValues(r *instanceRecord) []string { return nonEmpty(r.inst.PublicIPAddress) }

func instancePublicDNSValues(r *instanceRecord) []string { return nonEmpty(r.inst.PublicDNSName) }

func instanceSubnetValues(r *instanceRecord) []string { return nonEmpty(r.inst.SubnetID) }

func instanceVPCValues(r *instanceRecord) []string { return nonEmpty(r.inst.VpcID) }

func instanceSourceDestValues(r *instanceRecord) []string {
	return []string{boolString(!r.inst.SourceDestCheckDisabled)}
}

func instanceAllocationValues(r *instanceRecord) []string {
	if r.address == nil {
		return nil
	}

	return []string{r.address.AllocationID}
}

func instanceAssociationValues(r *instanceRecord) []string {
	if r.address == nil {
		return nil
	}

	return []string{r.address.AssociationID}
}

func instanceGroupIDValues(r *instanceRecord) []string {
	ids := make([]string, 0, len(r.inst.SecurityGroups))
	for _, g := range r.inst.SecurityGroups {
		ids = append(ids, g.GroupID)
	}

	return ids
}

func instanceGroupNameValues(r *instanceRecord) []string {
	names := make([]string, 0, len(r.inst.SecurityGroups))
	for _, g := range r.inst.SecurityGroups {
		names = append(names, g.GroupName)
	}

	return names
}

// filterValues returns the values the instance holds for a filter name.
func (r *instanceRecord) filterValues(name string) []string {
	if get, ok := instanceFilters[name]; ok {
		return get(r)
	}

	return tagFilterValues(r.inst.Tags, name)
}

// instanceSelection is the request of a DescribeInstances call beyond the
// instance IDs.
type instanceSelection struct {
	filters map[string][]string
	page    pageRequest
}

// parseInstanceSelection reads Filter.N, MaxResults and NextToken. AWS refuses
// MaxResults together with instance IDs.
func parseInstanceSelection(form url.Values, ids []string) (instanceSelection, error) {
	// A larger page size is not refused: AWS returns at most 1000 results.
	if n, err := strconv.Atoi(form.Get("MaxResults")); err == nil && n > maxPageResults {
		form = maps.Clone(form)
		form.Set("MaxResults", strconv.Itoa(maxPageResults))
	}

	page, err := parsePageRequest(form, minInstancesMaxResults, maxPageResults)
	if err != nil {
		return instanceSelection{}, err
	}

	if len(ids) > 0 && page.MaxResults > 0 {
		return instanceSelection{}, &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: "The parameter InstanceId cannot be used with the parameter MaxResults",
		}
	}

	return instanceSelection{filters: parseFiltersFromForm(form), page: page}, nil
}

// apply returns the page of the instances that satisfy every filter, still
// grouped by reservation, and the token of the next page. A filter name AWS
// does not document is an error.
func (s instanceSelection) apply(reservations []*Reservation, addresses []*Address, region string) ([]*Reservation, string, error) {
	// "tag-value" is missing from the DescribeInstances reference, but the user
	// guide and the AWS CLI examples filter instances by it.
	valid := filterNamesOf(instanceFilters, append(slices.Clone(unheldInstanceFilters), "tag-key", "tag-value")...)
	if err := validateTaggedFilterNames(s.filters, valid...); err != nil {
		return nil, "", err
	}

	records := instanceRecords(reservations, addresses, region)
	records = slices.DeleteFunc(records, func(r *instanceRecord) bool {
		return !matchFilterValues(s.filters, r.filterValues)
	})

	// Launch order within a reservation, which the key keeps.
	key := func(r *instanceRecord) string {
		return fmt.Sprintf("%s/%06d", r.reservationID, r.inst.LaunchIndex)
	}

	slices.SortFunc(records, func(a, b *instanceRecord) int { return strings.Compare(key(a), key(b)) })

	records, next, err := paginate(records, key, s.page)
	if err != nil {
		return nil, "", err
	}

	return groupByReservation(records), next, nil
}

// instanceRecords flattens the reservations into the records of their
// instances.
func instanceRecords(reservations []*Reservation, addresses []*Address, region string) []*instanceRecord {
	zoneIDs := make(map[string]string)
	for _, z := range zonesInRegion(region) {
		zoneIDs[z.Name] = z.ID
	}

	associated := make(map[string]*Address, len(addresses))

	for _, a := range addresses {
		if a.InstanceID != "" {
			associated[a.InstanceID] = a
		}
	}

	var records []*instanceRecord

	for _, res := range reservations {
		for _, inst := range res.Instances {
			records = append(records, &instanceRecord{
				inst:          inst,
				reservationID: res.ReservationID,
				ownerID:       res.OwnerID,
				zoneID:        zoneIDs[inst.AvailabilityZone],
				address:       associated[inst.InstanceID],
			})
		}
	}

	return records
}

// groupByReservation rebuilds the reservations of records that are ordered by
// reservation.
func groupByReservation(records []*instanceRecord) []*Reservation {
	var out []*Reservation

	for _, r := range records {
		if len(out) == 0 || out[len(out)-1].ReservationID != r.reservationID {
			out = append(out, &Reservation{ReservationID: r.reservationID, OwnerID: r.ownerID})
		}

		out[len(out)-1].Instances = append(out[len(out)-1].Instances, r.inst)
	}

	return out
}
