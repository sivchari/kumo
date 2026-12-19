package ec2

import (
	"net/http"

	"github.com/google/uuid"
)

// maxImagesMaxResults bounds MaxResults of DescribeImages, which the EC2 API
// reference leaves otherwise unbounded.
const maxImagesMaxResults = 1000

// DescribeImages handles the DescribeImages action against the built-in AMI
// catalog (see imageCatalog). Honoured parameters: ImageId.N, Owner.N,
// ExecutableBy.N, Filter.N, MaxResults and NextToken. IncludeDeprecated and
// IncludeDisabled are accepted and have no effect because the catalog has no
// deprecated or disabled images; DryRun is not supported.
func (s *Service) DescribeImages(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	page, err := parsePageRequest(r.Form, 1, maxImagesMaxResults)
	if err != nil {
		handleError(w, err)

		return
	}

	images, next, err := selectImages(
		parseIndexedListFromForm(r.Form, "ImageId"),
		parseIndexedListFromForm(r.Form, "Owner"),
		parseIndexedListFromForm(r.Form, "ExecutableBy"),
		parseFiltersFromForm(r.Form),
		page,
	)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLImage, 0, len(images))
	for _, img := range images {
		items = append(items, convertToXMLImage(img))
	}

	writeEC2XMLResponse(w, XMLDescribeImagesResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		ImagesSet: XMLImageSet{Items: items},
		NextToken: next,
	})
}

// convertToXMLImage converts a catalog image to its wire form.
func convertToXMLImage(img *imageInfo) XMLImage {
	return XMLImage{
		ImageID:         img.ID,
		ImageLocation:   img.manifestLocation(),
		ImageState:      imageStateAvailable,
		ImageOwnerID:    img.OwnerID,
		CreationDate:    img.CreationDate,
		IsPublic:        true,
		Architecture:    img.Architecture,
		ImageType:       imageTypeMachine,
		PlatformDetails: img.PlatformDetails,
		UsageOperation:  usageRunInstances,
		ImageOwnerAlias: img.OwnerAlias,
		Name:            img.Name,
		Description:     img.Description,
		RootDeviceType:  rootDeviceEBS,
		RootDeviceName:  img.RootDeviceName,
		BlockDeviceMapping: XMLImageBlockDeviceSet{Items: []XMLImageBlockDevice{{
			DeviceName: img.RootDeviceName,
			Ebs: XMLImageEbs{
				DeleteOnTermination: true,
				SnapshotID:          img.SnapshotID,
				VolumeSize:          img.VolumeSize,
				VolumeType:          img.VolumeType,
			},
		}}},
		VirtualizationType: virtualizationHVM,
		Hypervisor:         img.Hypervisor,
		EnaSupport:         true,
		SriovNetSupport:    img.SriovNetSupport,
		BootMode:           img.BootMode,
		TagSet:             XMLTagSet{Items: []XMLTag{}},
	}
}
