package ec2

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// Owner terms DescribeImages accepts besides an account ID.
const (
	ownerSelf             = "self"
	ownerAliasAmazon      = "amazon"
	ownerAliasMarketplace = "aws-marketplace"
	ownerAliasBackupVault = "aws-backup-vault"
	executableByAll       = "all"
)

// Account IDs that publish the images of the built-in catalog.
const (
	// amazonImageOwnerID publishes Amazon Linux and carries the "amazon" alias.
	amazonImageOwnerID = "137112412989"
	// canonicalImageOwnerID publishes Ubuntu. Canonical has no owner alias.
	canonicalImageOwnerID = "099720109477"
)

const (
	imageStateAvailable = "available"
	imageTypeMachine    = "machine"

	// accountIDLength is the number of digits of an AWS account ID.
	accountIDLength = 12

	amiIDPrefix = "ami-"
	// amiIDShortLength and amiIDLongLength are the two lengths of the hex
	// part of an AMI ID: the legacy 8-digit form and the 17-digit form.
	amiIDShortLength = 8
	amiIDLongLength  = 17

	errCodeInvalidAMIIDMalformed = "InvalidAMIID.Malformed"
	errCodeInvalidAMIIDNotFound  = "InvalidAMIID.NotFound"
	errCodeInvalidUserIDMalform  = "InvalidUserID.Malformed"
)

// imageInfo describes one AMI of the built-in catalog.
type imageInfo struct {
	ID              string
	Name            string
	Description     string
	Architecture    string
	OwnerID         string
	OwnerAlias      string
	CreationDate    string
	RootDeviceName  string
	SnapshotID      string
	VolumeSize      int
	VolumeType      string
	Hypervisor      string
	BootMode        string
	PlatformDetails string
	SriovNetSupport string
	// PublicParameters are the names of the public Systems Manager parameters
	// that hold this image's ID. Only names that promise its kernel,
	// architecture and root volume type belong here.
	PublicParameters []string
}

// The prefixes of the public parameters that name the catalog images.
const (
	amazonLinuxParameters  = "/aws/service/ami-amazon-linux-latest/"
	ubuntuServerParameters = "/aws/service/canonical/ubuntu/server/"
)

// virtualizationHVM and rootDeviceEBS are what every catalog image reports.
const (
	virtualizationHVM = "hvm"
	rootDeviceEBS     = "ebs"
	usageRunInstances = "RunInstances"
	hypervisorXen     = "xen"
	platformLinux     = "Linux/UNIX"
	sriovSimple       = "simple"
	bootModeUEFIPref  = "uefi-preferred"
	bootModeLegacy    = "legacy-bios"
	volumeGP3         = "gp3"
	volumeGP2         = "gp2"
	deviceXvda        = "/dev/xvda"
	deviceSda1        = "/dev/sda1"
	archX86           = "x86_64"
	archARM           = "arm64"
)

// imageCatalog is the fixed set of AMIs kumo reports. kumo has no real
// images, so the catalog gives data "aws_ami" and DescribeImages something
// deterministic to find: Amazon Linux 2023, Amazon Linux 2 and Ubuntu 22.04 /
// 24.04, for x86_64 and arm64 where AWS publishes both. The IDs are fixed and
// the same in every region. Entries are ordered by ID, the order
// DescribeImages pages in.
var imageCatalog = []imageInfo{
	{
		ID:             "ami-0a1b2c3d4e5f60001",
		Name:           "al2023-ami-2023.6.20250115.0-kernel-6.1-x86_64",
		Description:    "Amazon Linux 2023 AMI 2023.6.20250115.0 x86_64 HVM kernel-6.1",
		Architecture:   archX86,
		OwnerID:        amazonImageOwnerID,
		OwnerAlias:     ownerAliasAmazon,
		CreationDate:   "2025-01-15T22:46:59.000Z",
		RootDeviceName: deviceXvda,
		SnapshotID:     "snap-0a1b2c3d4e5f60001",
		// "al2023-ami-kernel-default-*" is not listed: it has named kernel 6.18
		// since 2026-08-17, and this image runs 6.1.
		PublicParameters: []string{amazonLinuxParameters + "al2023-ami-kernel-6.1-x86_64"},
		VolumeSize:       8,
		VolumeType:       volumeGP3,
		Hypervisor:       hypervisorXen,
		BootMode:         bootModeUEFIPref,
		PlatformDetails:  platformLinux,
		SriovNetSupport:  sriovSimple,
	},
	{
		ID:               "ami-0a1b2c3d4e5f60002",
		Name:             "al2023-ami-2023.6.20250115.0-kernel-6.1-arm64",
		Description:      "Amazon Linux 2023 AMI 2023.6.20250115.0 arm64 HVM kernel-6.1",
		Architecture:     archARM,
		OwnerID:          amazonImageOwnerID,
		OwnerAlias:       ownerAliasAmazon,
		CreationDate:     "2025-01-15T22:48:21.000Z",
		RootDeviceName:   deviceXvda,
		SnapshotID:       "snap-0a1b2c3d4e5f60002",
		PublicParameters: []string{amazonLinuxParameters + "al2023-ami-kernel-6.1-arm64"},
		VolumeSize:       8,
		VolumeType:       volumeGP3,
		Hypervisor:       hypervisorXen,
		BootMode:         bootModeUEFIPref,
		PlatformDetails:  platformLinux,
		SriovNetSupport:  sriovSimple,
	},
	{
		ID:             "ami-0a1b2c3d4e5f60003",
		Name:           "amzn2-ami-kernel-5.10-hvm-2.0.20250115.0-x86_64-gp2",
		Description:    "Amazon Linux 2 Kernel 5.10 AMI 2.0.20250115.0 x86_64 HVM gp2",
		Architecture:   archX86,
		OwnerID:        amazonImageOwnerID,
		OwnerAlias:     ownerAliasAmazon,
		CreationDate:   "2025-01-15T19:02:40.000Z",
		RootDeviceName: deviceXvda,
		SnapshotID:     "snap-0a1b2c3d4e5f60003",
		PublicParameters: []string{
			amazonLinuxParameters + "amzn2-ami-kernel-5.10-hvm-x86_64-gp2",
			// Amazon Linux 2 documents the default kernel as an alias for 5.10.
			amazonLinuxParameters + "amzn2-ami-kernel-default-hvm-x86_64-gp2",
		},
		VolumeSize:      8,
		VolumeType:      volumeGP2,
		Hypervisor:      hypervisorXen,
		BootMode:        bootModeLegacy,
		PlatformDetails: platformLinux,
		SriovNetSupport: sriovSimple,
	},
	{
		ID:             "ami-0a1b2c3d4e5f60004",
		Name:           "ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-amd64-server-20250115",
		Description:    "Canonical, Ubuntu, 24.04, amd64 noble image",
		Architecture:   archX86,
		OwnerID:        canonicalImageOwnerID,
		CreationDate:   "2025-01-15T10:21:08.000Z",
		RootDeviceName: deviceSda1,
		SnapshotID:     "snap-0a1b2c3d4e5f60004",
		PublicParameters: []string{
			ubuntuServerParameters + "24.04/stable/current/amd64/hvm/ebs-gp3/ami-id",
			ubuntuServerParameters + "noble/stable/current/amd64/hvm/ebs-gp3/ami-id",
		},
		VolumeSize:      8,
		VolumeType:      volumeGP3,
		Hypervisor:      hypervisorXen,
		BootMode:        bootModeUEFIPref,
		PlatformDetails: platformLinux,
		SriovNetSupport: sriovSimple,
	},
	{
		ID:             "ami-0a1b2c3d4e5f60005",
		Name:           "ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-arm64-server-20250115",
		Description:    "Canonical, Ubuntu, 24.04, arm64 noble image",
		Architecture:   archARM,
		OwnerID:        canonicalImageOwnerID,
		CreationDate:   "2025-01-15T10:24:52.000Z",
		RootDeviceName: deviceSda1,
		SnapshotID:     "snap-0a1b2c3d4e5f60005",
		PublicParameters: []string{
			ubuntuServerParameters + "24.04/stable/current/arm64/hvm/ebs-gp3/ami-id",
			ubuntuServerParameters + "noble/stable/current/arm64/hvm/ebs-gp3/ami-id",
		},
		VolumeSize:      8,
		VolumeType:      volumeGP3,
		Hypervisor:      hypervisorXen,
		BootMode:        bootModeUEFIPref,
		PlatformDetails: platformLinux,
		SriovNetSupport: sriovSimple,
	},
	{
		ID:             "ami-0a1b2c3d4e5f60006",
		Name:           "ubuntu/images/hvm-ssd/ubuntu-jammy-22.04-amd64-server-20241212",
		Description:    "Canonical, Ubuntu, 22.04 LTS, amd64 jammy image",
		Architecture:   archX86,
		OwnerID:        canonicalImageOwnerID,
		CreationDate:   "2024-12-12T08:15:33.000Z",
		RootDeviceName: deviceSda1,
		SnapshotID:     "snap-0a1b2c3d4e5f60006",
		PublicParameters: []string{
			ubuntuServerParameters + "22.04/stable/current/amd64/hvm/ebs-gp2/ami-id",
			ubuntuServerParameters + "jammy/stable/current/amd64/hvm/ebs-gp2/ami-id",
		},
		VolumeSize:      8,
		VolumeType:      volumeGP2,
		Hypervisor:      hypervisorXen,
		BootMode:        bootModeUEFIPref,
		PlatformDetails: platformLinux,
		SriovNetSupport: sriovSimple,
	},
	{
		ID:             "ami-0a1b2c3d4e5f60007",
		Name:           "ubuntu/images/hvm-ssd/ubuntu-jammy-22.04-arm64-server-20241212",
		Description:    "Canonical, Ubuntu, 22.04 LTS, arm64 jammy image",
		Architecture:   archARM,
		OwnerID:        canonicalImageOwnerID,
		CreationDate:   "2024-12-12T08:19:47.000Z",
		RootDeviceName: deviceSda1,
		SnapshotID:     "snap-0a1b2c3d4e5f60007",
		PublicParameters: []string{
			ubuntuServerParameters + "22.04/stable/current/arm64/hvm/ebs-gp2/ami-id",
			ubuntuServerParameters + "jammy/stable/current/arm64/hvm/ebs-gp2/ami-id",
		},
		VolumeSize:      8,
		VolumeType:      volumeGP2,
		Hypervisor:      hypervisorXen,
		BootMode:        bootModeUEFIPref,
		PlatformDetails: platformLinux,
		SriovNetSupport: sriovSimple,
	},
}

// imageFilterNames are the filters DescribeImages documents (EC2 API
// reference), besides "tag:<key>". Names kumo holds no data for, such as
// "kernel-id", are accepted and match nothing, as they do for an image that
// lacks the attribute.
var imageFilterNames = []string{
	filterNameArchitecture,
	filterNameDeleteOnTermination,
	filterNameDeviceName,
	"block-device-mapping.encrypted",
	"block-device-mapping.snapshot-id",
	"block-device-mapping.volume-size",
	"block-device-mapping.volume-type",
	filterNameBootMode,
	"creation-date",
	filterNameDescription,
	filterNameEnaSupport,
	"free-tier-eligible",
	filterNameHypervisor,
	"image-allowed",
	filterNameImageID,
	"image-type",
	"is-public",
	"kernel-id",
	"manifest-location",
	"name",
	filterNameOwnerAlias,
	filterNameOwnerID,
	"platform",
	"product-code",
	"product-code.type",
	"public-ssm-parameter-name",
	"ramdisk-id",
	filterNameRootDeviceName,
	filterNameRootDeviceType,
	"source-image-id",
	"source-image-region",
	"source-instance-id",
	"sriov-net-support",
	filterNameState,
	"state-reason-code",
	"state-reason-message",
	"tag-key",
	filterNameVirtualizationType,
}

// one returns a single-value filter getter.
func one(get func(img *imageInfo) string) func(img *imageInfo) []string {
	return func(img *imageInfo) []string { return []string{get(img)} }
}

// constant returns a filter getter that reports the same value for every
// image. Catalog images are all public, available, EBS-backed, HVM,
// ENA-capable, unencrypted machine images that delete their root volume on
// termination, and are never tagged, deprecated or disabled.
func constant(value string) func(img *imageInfo) []string {
	return func(*imageInfo) []string { return []string{value} }
}

// imageFilterGetters returns the values an image holds for each filter name.
// A documented filter that is absent here, such as "kernel-id", matches
// nothing, as it does for an image that lacks the attribute.
var imageFilterGetters = map[string]func(img *imageInfo) []string{
	filterNameArchitecture:             one(func(img *imageInfo) string { return img.Architecture }),
	filterNameDeleteOnTermination:      constant(valueTrue),
	filterNameDeviceName:               one(func(img *imageInfo) string { return img.RootDeviceName }),
	"block-device-mapping.encrypted":   constant(valueFalse),
	"block-device-mapping.snapshot-id": one(func(img *imageInfo) string { return img.SnapshotID }),
	"block-device-mapping.volume-size": one(func(img *imageInfo) string { return strconv.Itoa(img.VolumeSize) }),
	"block-device-mapping.volume-type": one(func(img *imageInfo) string { return img.VolumeType }),
	filterNameBootMode:                 one(func(img *imageInfo) string { return img.BootMode }),
	"creation-date":                    one(func(img *imageInfo) string { return img.CreationDate }),
	"description":                      one(func(img *imageInfo) string { return img.Description }),
	filterNameEnaSupport:               constant(valueTrue),
	filterNameHypervisor:               one(func(img *imageInfo) string { return img.Hypervisor }),
	filterNameImageID:                  one(func(img *imageInfo) string { return img.ID }),
	"image-type":                       constant(imageTypeMachine),
	"is-public":                        constant(valueTrue),
	"manifest-location":                one((*imageInfo).manifestLocation),
	"name":                             one(func(img *imageInfo) string { return img.Name }),
	filterNameOwnerAlias: func(img *imageInfo) []string {
		if img.OwnerAlias == "" {
			return nil
		}

		return []string{img.OwnerAlias}
	},
	"owner-id":                   one(func(img *imageInfo) string { return img.OwnerID }),
	filterNameRootDeviceName:     one(func(img *imageInfo) string { return img.RootDeviceName }),
	filterNameRootDeviceType:     constant(rootDeviceEBS),
	"sriov-net-support":          one(func(img *imageInfo) string { return img.SriovNetSupport }),
	filterNameState:              constant(imageStateAvailable),
	filterNameVirtualizationType: constant(virtualizationHVM),
}

// imageFilterValues returns the values the image holds for a filter name.
func imageFilterValues(img *imageInfo, name string) []string {
	get, ok := imageFilterGetters[name]
	if !ok {
		return nil
	}

	return get(img)
}

// manifestLocation is the ImageLocation AWS reports: "<owner>/<name>", with
// the owner alias in place of the account ID where there is one.
func (img *imageInfo) manifestLocation() string {
	owner := img.OwnerID
	if img.OwnerAlias != "" {
		owner = img.OwnerAlias
	}

	return owner + "/" + img.Name
}

// isAMIID reports whether id has the shape of an AMI ID: "ami-" followed by 8
// or 17 hex digits.
func isAMIID(id string) bool {
	hexPart, ok := strings.CutPrefix(id, amiIDPrefix)
	if !ok || (len(hexPart) != amiIDShortLength && len(hexPart) != amiIDLongLength) {
		return false
	}

	for _, c := range hexPart {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}

	return true
}

// isAccountID reports whether s is a 12-digit AWS account ID.
func isAccountID(s string) bool {
	if len(s) != accountIDLength {
		return false
	}

	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}

	return true
}

// ownerMatches reports whether img belongs to the owner term: "self" for
// this account, an alias for its publisher, or an account ID.
func ownerMatches(img *imageInfo, term string) bool {
	switch term {
	case ownerSelf:
		return img.OwnerID == service.AccountID()
	case ownerAliasAmazon, ownerAliasMarketplace, ownerAliasBackupVault:
		return img.OwnerAlias == term
	}

	return img.OwnerID == term
}

// executableByMatches reports whether the user may launch img. Every catalog
// image is public. For an account ("self" being this one) only the images it
// owns are returned, since the catalog has no launch permissions.
func executableByMatches(img *imageInfo, user string) bool {
	switch user {
	case executableByAll:
		return true
	case ownerSelf:
		return img.OwnerID == service.AccountID()
	}

	return img.OwnerID == user
}

// validateImageQuery rejects owners, executable users, filters and image IDs
// DescribeImages does not accept.
func validateImageQuery(ids, owners, executableBy []string, filters map[string][]string) error {
	for _, o := range owners {
		if o != ownerSelf && o != ownerAliasAmazon && o != ownerAliasMarketplace && o != ownerAliasBackupVault && !isAccountID(o) {
			return &Error{Code: errCodeInvalidUserIDMalform, Message: fmt.Sprintf("Invalid user id: %q", o)}
		}
	}

	for _, u := range executableBy {
		if u != ownerSelf && u != executableByAll && !isAccountID(u) {
			return &Error{Code: errCodeInvalidUserIDMalform, Message: fmt.Sprintf("Invalid user id: %q", u)}
		}
	}

	if err := validateTaggedFilterNames(filters, imageFilterNames...); err != nil {
		return err
	}

	return validateImageIDs(ids)
}

// selectImages applies ImageId.N, Owner.N, ExecutableBy.N, Filter.N and the
// page request to the catalog, in image ID order.
func selectImages(ids, owners, executableBy []string, filters map[string][]string, page pageRequest) ([]*imageInfo, string, error) {
	if err := validateImageQuery(ids, owners, executableBy, filters); err != nil {
		return nil, "", err
	}

	selected := make([]*imageInfo, 0, len(imageCatalog))

	for i := range imageCatalog {
		img := &imageCatalog[i]

		if len(ids) > 0 && !containsString(ids, img.ID) {
			continue
		}

		if len(owners) > 0 && !anyOwnerMatches(img, owners) {
			continue
		}

		if len(executableBy) > 0 && !anyExecutableByMatches(img, executableBy) {
			continue
		}

		if matchFilterValues(filters, func(name string) []string { return imageFilterValues(img, name) }) {
			selected = append(selected, img)
		}
	}

	sort.Slice(selected, func(i, j int) bool { return selected[i].ID < selected[j].ID })

	return paginate(selected, func(img *imageInfo) string { return img.ID }, page)
}

func anyOwnerMatches(img *imageInfo, owners []string) bool {
	for _, o := range owners {
		if ownerMatches(img, o) {
			return true
		}
	}

	return false
}

func anyExecutableByMatches(img *imageInfo, users []string) bool {
	for _, u := range users {
		if executableByMatches(img, u) {
			return true
		}
	}

	return false
}

// validateImageIDs rejects an ID that is not shaped like an AMI ID
// (InvalidAMIID.Malformed) and an AMI ID that is not in the catalog
// (InvalidAMIID.NotFound). A malformed ID is reported before a missing one,
// whatever their order in ids.
func validateImageIDs(ids []string) error {
	for _, id := range ids {
		if !isAMIID(id) {
			return &Error{
				Code:    errCodeInvalidAMIIDMalformed,
				Message: fmt.Sprintf("Invalid id: %q (expecting \"ami-...\")", id),
			}
		}
	}

	var missing []string

	for _, id := range ids {
		if !catalogHasImage(id) && !containsString(missing, id) {
			missing = append(missing, id)
		}
	}

	switch len(missing) {
	case 0:
		return nil
	case 1:
		return &Error{
			Code:    errCodeInvalidAMIIDNotFound,
			Message: fmt.Sprintf("The image id '[%s]' does not exist", missing[0]),
		}
	}

	return &Error{
		Code:    errCodeInvalidAMIIDNotFound,
		Message: fmt.Sprintf("The image ids '[%s]' do not exist", strings.Join(missing, ", ")),
	}
}

func catalogHasImage(id string) bool {
	for i := range imageCatalog {
		if imageCatalog[i].ID == id {
			return true
		}
	}

	return false
}
