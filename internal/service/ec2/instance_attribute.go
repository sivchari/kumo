package ec2

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"regexp"

	"github.com/google/uuid"
)

// Instance attributes DescribeInstanceAttribute reports besides the ones
// ModifyInstanceAttribute changes.
const (
	attrKernel          = "kernel"
	attrRamdisk         = "ramdisk"
	attrRootDeviceName  = "rootDeviceName"
	attrProductCodes    = "productCodes"
	attrSriovNetSupport = "sriovNetSupport"
	attrEnaSupport      = "enaSupport"
	attrEnclaveOptions  = "enclaveOptions"

	errCodeInvalidInstanceIDMalformed = "InvalidInstanceID.Malformed"
)

// XMLAttributeString is an attribute of one string value.
type XMLAttributeString struct {
	Value string `xml:"value"`
}

// XMLAttributeBool is an attribute of one boolean value.
type XMLAttributeBool struct {
	Value bool `xml:"value"`
}

// XMLUserDataAttribute is the user data of an instance. The value is absent
// for an instance launched without user data.
type XMLUserDataAttribute struct {
	Value string `xml:"value,omitempty"`
}

// XMLProductCodeSet is the product codes of an instance.
type XMLProductCodeSet struct {
	Items []XMLProductCode `xml:"item"`
}

// XMLProductCode is a product code attached to an instance.
type XMLProductCode struct {
	ProductCode string `xml:"productCode"`
	Type        string `xml:"type"`
}

// XMLDescribeInstanceAttributeResponse is the XML response for
// DescribeInstanceAttribute. Only the member of the requested attribute is set.
type XMLDescribeInstanceAttributeResponse struct {
	XMLName                           xml.Name                   `xml:"DescribeInstanceAttributeResponse"`
	Xmlns                             string                     `xml:"xmlns,attr"`
	RequestID                         string                     `xml:"requestId"`
	InstanceID                        string                     `xml:"instanceId"`
	BlockDeviceMapping                *XMLInstanceBlockDeviceSet `xml:"blockDeviceMapping,omitempty"`
	DisableAPITermination             *XMLAttributeBool          `xml:"disableApiTermination,omitempty"`
	DisableAPIStop                    *XMLAttributeBool          `xml:"disableApiStop,omitempty"`
	EbsOptimized                      *XMLAttributeBool          `xml:"ebsOptimized,omitempty"`
	EnaSupport                        *XMLAttributeBool          `xml:"enaSupport,omitempty"`
	EnclaveOptions                    *XMLEnabled                `xml:"enclaveOptions,omitempty"`
	GroupSet                          *XMLGroupSet               `xml:"groupSet,omitempty"`
	InstanceInitiatedShutdownBehavior *XMLAttributeString        `xml:"instanceInitiatedShutdownBehavior,omitempty"`
	InstanceType                      *XMLAttributeString        `xml:"instanceType,omitempty"`
	Kernel                            *XMLAttributeString        `xml:"kernel,omitempty"`
	ProductCodes                      *XMLProductCodeSet         `xml:"productCodes,omitempty"`
	Ramdisk                           *XMLAttributeString        `xml:"ramdisk,omitempty"`
	RootDeviceName                    *XMLAttributeString        `xml:"rootDeviceName,omitempty"`
	SourceDestCheck                   *XMLAttributeBool          `xml:"sourceDestCheck,omitempty"`
	SriovNetSupport                   *XMLAttributeString        `xml:"sriovNetSupport,omitempty"`
	UserData                          *XMLUserDataAttribute      `xml:"userData,omitempty"`
}

// DescribeInstanceAttribute returns the instance as it reads, from which the
// handler picks the attribute asked for.
func (m *MemoryStorage) DescribeInstanceAttribute(_ context.Context, instanceID string) (*Instance, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	inst, ok := m.Instances[instanceID]
	if !ok {
		return nil, instanceNotFound(instanceID)
	}

	return m.instanceViewLocked(inst), nil
}

// legacyInstanceIDPattern is the shape of the instance IDs kumo issued before
// it followed AWS's, which persisted state may still hold.
var legacyInstanceIDPattern = regexp.MustCompile(`^i-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{3}$`)

// checkInstanceID rejects an ID that is not shaped like an instance ID, which
// AWS answers before it looks the instance up.
func checkInstanceID(id string) error {
	if !hasResourceIDShape(id, instanceIDPrefix) && !legacyInstanceIDPattern.MatchString(id) {
		return &Error{
			Code:    errCodeInvalidInstanceIDMalformed,
			Message: fmt.Sprintf("Invalid id: %q (expecting \"i-...\")", id),
		}
	}

	return nil
}

// DescribeInstanceAttribute handles the DescribeInstanceAttribute action. The
// response holds only the attribute asked for. DryRun is not supported.
func (s *Service) DescribeInstanceAttribute(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	instanceID, attribute := r.Form.Get("InstanceId"), r.Form.Get("Attribute")

	if !requireEC2Parameter(w, instanceID == "", "InstanceId") || !requireEC2Parameter(w, attribute == "", "Attribute") {
		return
	}

	fill, ok := instanceAttributeFillers[attribute]
	if !ok {
		handleError(w, invalidValue("attribute", attribute))

		return
	}

	if err := checkInstanceID(instanceID); err != nil {
		handleError(w, err)

		return
	}

	inst, err := s.storage.DescribeInstanceAttribute(r.Context(), instanceID)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := XMLDescribeInstanceAttributeResponse{
		Xmlns:      ec2XMLNS,
		RequestID:  uuid.New().String(),
		InstanceID: inst.InstanceID,
	}

	fill(&resp, inst)

	writeEC2XMLResponse(w, resp)
}

// instanceAttributeFillers set, for each attribute DescribeInstanceAttribute
// reports, the member of the response that holds it.
var instanceAttributeFillers = map[string]func(*XMLDescribeInstanceAttributeResponse, *Instance){
	attrInstanceType: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		r.InstanceType = &XMLAttributeString{Value: i.InstanceType}
	},
	attrKernel:  func(r *XMLDescribeInstanceAttributeResponse, _ *Instance) { r.Kernel = &XMLAttributeString{} },
	attrRamdisk: func(r *XMLDescribeInstanceAttributeResponse, _ *Instance) { r.Ramdisk = &XMLAttributeString{} },
	attrUserData: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		r.UserData = &XMLUserDataAttribute{Value: i.UserData}
	},
	attrDisableAPITermination: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		r.DisableAPITermination = &XMLAttributeBool{Value: i.DisableAPITermination}
	},
	attrDisableAPIStop: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		r.DisableAPIStop = &XMLAttributeBool{Value: i.DisableAPIStop}
	},
	attrShutdownBehavior: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		r.InstanceInitiatedShutdownBehavior = &XMLAttributeString{Value: i.ShutdownBehavior}
	},
	attrRootDeviceName: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		r.RootDeviceName = &XMLAttributeString{Value: i.RootDeviceName}
	},
	attrBlockDeviceMapping: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		if r.BlockDeviceMapping = convertToXMLBlockDevices(i.BlockDeviceMappings); r.BlockDeviceMapping == nil {
			r.BlockDeviceMapping = &XMLInstanceBlockDeviceSet{}
		}
	},
	attrProductCodes: func(r *XMLDescribeInstanceAttributeResponse, _ *Instance) { r.ProductCodes = &XMLProductCodeSet{} },
	attrSourceDestCheck: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		r.SourceDestCheck = &XMLAttributeBool{Value: !i.SourceDestCheckDisabled}
	},
	attrGroupSet: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		groups := make([]XMLGroupIdentifier, 0, len(i.SecurityGroups))
		for _, sg := range i.SecurityGroups {
			groups = append(groups, XMLGroupIdentifier(sg))
		}

		r.GroupSet = &XMLGroupSet{Items: groups}
	},
	attrEbsOptimized: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		r.EbsOptimized = &XMLAttributeBool{Value: i.EbsOptimized}
	},
	attrSriovNetSupport: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		r.SriovNetSupport = &XMLAttributeString{Value: instanceSriovSupport(i)}
	},
	attrEnaSupport: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		r.EnaSupport = &XMLAttributeBool{Value: instanceEnaSupport(i)}
	},
	attrEnclaveOptions: func(r *XMLDescribeInstanceAttributeResponse, i *Instance) {
		r.EnclaveOptions = &XMLEnabled{Enabled: i.EnclaveEnabled}
	},
}
