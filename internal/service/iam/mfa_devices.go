package iam

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	maxMFADevicesPerUser  = 8
	minSerialNumberLength = 9
	maxSerialNumberLength = 256
	mfaDevicesScope       = "mfa-devices:"
	virtualMFAScope       = "virtual-mfa-devices:"

	assignmentAssigned   = "Assigned"
	assignmentUnassigned = "Unassigned"
	assignmentAny        = "Any"
)

var (
	serialNumberPattern = regexp.MustCompile(`^[\w+=/:,.@-]+$`)
	mfaCodePattern      = regexp.MustCompile(`^\d{6}$`)
)

// MFADevice is a multi-factor authentication device. A virtual one exists by
// itself; a hardware one is known only while a user holds it.
type MFADevice struct {
	SerialNumber string
	Virtual      bool
	// UserName is empty while no user holds the device.
	UserName   string
	EnableDate *time.Time
	Tags       []Tag
}

// NewVirtualMFADevice is a virtual device as its creation reports it. Seed is
// the base64 form of the secret an authenticator is set up with; kumo renders
// no QR code.
type NewVirtualMFADevice struct {
	SerialNumber string `xml:"SerialNumber"`
	Seed         string `xml:"Base32StringSeed"`
	Tags         []Tag  `xml:"Tags>member,omitempty"`
}

// VirtualMFADevice is a virtual device as listings report it.
type VirtualMFADevice struct {
	SerialNumber string     `xml:"SerialNumber"`
	User         *User      `xml:"User,omitempty"`
	EnableDate   *time.Time `xml:"EnableDate,omitempty"`
}

// AssignedMFADevice is a device a user holds.
type AssignedMFADevice struct {
	UserName     string    `xml:"UserName"`
	SerialNumber string    `xml:"SerialNumber"`
	EnableDate   time.Time `xml:"EnableDate"`
}

// CreateVirtualMFADeviceResult holds the new device.
type CreateVirtualMFADeviceResult struct {
	VirtualMFADevice NewVirtualMFADevice `xml:"VirtualMFADevice"`
}

// CreateVirtualMFADeviceResponse represents a CreateVirtualMFADevice response.
type CreateVirtualMFADeviceResponse struct {
	CreateVirtualMFADeviceResult CreateVirtualMFADeviceResult `xml:"CreateVirtualMFADeviceResult"`
	ResponseMetadata             ResponseMetadata             `xml:"ResponseMetadata"`
}

// ListVirtualMFADevicesResult is one page of virtual devices.
type ListVirtualMFADevicesResult struct {
	VirtualMFADevices Members[VirtualMFADevice] `xml:"VirtualMFADevices"`
	IsTruncated       bool                      `xml:"IsTruncated"`
	Marker            string                    `xml:"Marker,omitempty"`
}

// ListVirtualMFADevicesResponse represents a ListVirtualMFADevices response.
type ListVirtualMFADevicesResponse struct {
	ListVirtualMFADevicesResult ListVirtualMFADevicesResult `xml:"ListVirtualMFADevicesResult"`
	ResponseMetadata            ResponseMetadata            `xml:"ResponseMetadata"`
}

// ListMFADevicesResult is one page of the devices of a user.
type ListMFADevicesResult struct {
	MFADevices  Members[AssignedMFADevice] `xml:"MFADevices"`
	IsTruncated bool                       `xml:"IsTruncated"`
	Marker      string                     `xml:"Marker,omitempty"`
}

// ListMFADevicesResponse represents a ListMFADevices response.
type ListMFADevicesResponse struct {
	ListMFADevicesResult ListMFADevicesResult `xml:"ListMFADevicesResult"`
	ResponseMetadata     ResponseMetadata     `xml:"ResponseMetadata"`
}

// EnableMFADeviceResponse represents an EnableMFADevice response.
type EnableMFADeviceResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// DeactivateMFADeviceResponse represents a DeactivateMFADevice response.
type DeactivateMFADeviceResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// DeleteVirtualMFADeviceResponse represents a DeleteVirtualMFADevice response.
type DeleteVirtualMFADeviceResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// TagMFADeviceResponse represents a TagMFADevice response.
type TagMFADeviceResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// UntagMFADeviceResponse represents an UntagMFADevice response.
type UntagMFADeviceResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListMFADeviceTagsResponse represents a ListMFADeviceTags response.
type ListMFADeviceTagsResponse struct {
	ListMFADeviceTagsResult ResourceTags     `xml:"ListMFADeviceTagsResult"`
	ResponseMetadata        ResponseMetadata `xml:"ResponseMetadata"`
}

func noSuchMFADevice(serial string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("MFA Device with serial number %s cannot be found.", serial)}
}

// mfaDevicesLocked returns every device in serial number order; the caller must
// hold s.mu.
func (s *MemoryStorage) mfaDevicesLocked() []*MFADevice {
	devices := make([]*MFADevice, 0, len(s.MFADevices))
	for _, serial := range slices.Sorted(maps.Keys(s.MFADevices)) {
		devices = append(devices, s.MFADevices[serial])
	}

	return devices
}

// CreateVirtualMFADevice creates a device that no user holds yet.
func (s *MemoryStorage) CreateVirtualMFADevice(_ context.Context, path, name string, tags []Tag) (*MFADevice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if path == "" {
		path = defaultPath
	}

	serial := fmt.Sprintf("arn:aws:iam::%s:mfa%s%s", s.accountID, path, name)
	if _, _, exists := findName(s.MFADevices, serial); exists {
		return nil, &Error{Code: errEntityAlreadyExists, Message: "MFADevice entity at the same path and name already exists."}
	}

	device := &MFADevice{SerialNumber: serial, Virtual: true, Tags: tags}
	s.MFADevices[serial] = device

	s.saveLocked()

	out := *device
	out.Tags = slices.Clone(tags)

	return &out, nil
}

// DeleteVirtualMFADevice deletes a virtual device that no user holds.
func (s *MemoryStorage) DeleteVirtualMFADevice(_ context.Context, serial string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	device, ok := s.MFADevices[serial]
	if !ok || !device.Virtual {
		return noSuchMFADevice(serial)
	}

	if device.UserName != "" {
		return &Error{Code: errDeleteConflict, Message: "Cannot delete entity, must deactivate the MFA device first."}
	}

	delete(s.MFADevices, serial)

	s.saveLocked()

	return nil
}

// EnableMFADevice gives a user a device. A serial number that is not an ARN is
// that of a hardware device.
func (s *MemoryStorage) EnableMFADevice(_ context.Context, userName, serial string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	name, _, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	device, ok := s.MFADevices[serial]
	if !ok {
		if strings.HasPrefix(serial, "arn:") {
			return noSuchMFADevice(serial)
		}

		device = &MFADevice{SerialNumber: serial}
	}

	if device.UserName != "" {
		return &Error{Code: errEntityAlreadyExists, Message: "The MFA device is already assigned to a user."}
	}

	held := 0

	for _, d := range s.MFADevices {
		if d.UserName == name {
			held++
		}
	}

	if held >= maxMFADevicesPerUser {
		return &Error{Code: errLimitExceeded, Message: fmt.Sprintf("Cannot exceed quota for MFADevicesPerUser: %d", maxMFADevicesPerUser)}
	}

	now := time.Now().UTC()
	device.UserName, device.EnableDate = name, &now
	s.MFADevices[serial] = device

	s.saveLocked()

	return nil
}

// DeactivateMFADevice takes a device from the user that holds it.
func (s *MemoryStorage) DeactivateMFADevice(_ context.Context, userName, serial string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	name, _, err := s.userLocked(userName)
	if err != nil {
		return err
	}

	device, ok := s.MFADevices[serial]
	if !ok || device.UserName != name {
		return noSuchMFADevice(serial)
	}

	device.UserName, device.EnableDate = "", nil

	if !device.Virtual {
		delete(s.MFADevices, serial)
	}

	s.saveLocked()

	return nil
}

// ListMFADevices lists the devices of a user.
func (s *MemoryStorage) ListMFADevices(_ context.Context, userName string, page PageRequest) ([]AssignedMFADevice, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	name, user, err := s.userLocked(userName)
	if err != nil {
		return nil, PageInfo{}, err
	}

	var devices []AssignedMFADevice

	for _, d := range s.mfaDevicesLocked() {
		if d.UserName == name && d.EnableDate != nil {
			devices = append(devices, AssignedMFADevice{UserName: user.UserName, SerialNumber: d.SerialNumber, EnableDate: *d.EnableDate})
		}
	}

	serial := func(d AssignedMFADevice) string { return d.SerialNumber }

	return paginate(devices, serial, mfaDevicesScope+name, page, false)
}

// ListVirtualMFADevices lists the virtual devices whose assignment matches
// status: Assigned, Unassigned or Any.
func (s *MemoryStorage) ListVirtualMFADevices(_ context.Context, status string, page PageRequest) ([]VirtualMFADevice, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var devices []VirtualMFADevice

	for _, d := range s.mfaDevicesLocked() {
		assigned := d.UserName != ""
		if !d.Virtual || (status == assignmentAssigned && !assigned) || (status == assignmentUnassigned && assigned) {
			continue
		}

		view := VirtualMFADevice{SerialNumber: d.SerialNumber}

		if user, ok := s.Users[d.UserName]; ok && d.EnableDate != nil {
			date := *d.EnableDate
			view.User, view.EnableDate = copyUser(user), &date
			view.User.Tags = nil
		}

		devices = append(devices, view)
	}

	serial := func(d VirtualMFADevice) string { return d.SerialNumber }

	return paginate(devices, serial, virtualMFAScope+status, page, false)
}

// validateSerialNumber checks the serial number of a device.
func validateSerialNumber(serial string) *Error {
	switch {
	case serial == "":
		return missingParam("SerialNumber")
	case len(serial) < minSerialNumberLength:
		return validationFailure("SerialNumber", serial, "Member must have length greater than or equal to 9")
	case len(serial) > maxSerialNumberLength:
		return validationFailure("SerialNumber", serial, "Member must have length less than or equal to 256")
	case !serialNumberPattern.MatchString(serial):
		return validationFailure("SerialNumber", serial, `Member must satisfy regular expression pattern: [\w+=/:,.@-]+`)
	}

	return nil
}

// validateMFACode checks one code of a device. kumo cannot tell whether it is
// the right one.
func validateMFACode(param, code string) *Error {
	switch {
	case code == "":
		return missingParam(param)
	case !mfaCodePattern.MatchString(code):
		return validationFailure(param, code, `Member must satisfy regular expression pattern: [\d]{6}`)
	}

	return nil
}

// CreateVirtualMFADevice handles the CreateVirtualMFADevice action.
func (s *Service) CreateVirtualMFADevice(w http.ResponseWriter, r *http.Request) {
	name, path, tags := getFormValue(r, "VirtualMFADeviceName"), getFormValue(r, "Path"), parseTags(r)
	if !checkParams(w, validateName("VirtualMFADeviceName", name), validatePath("Path", path), validateOptionalTags(tags)) {
		return
	}

	device, err := s.storage.CreateVirtualMFADevice(r.Context(), path, name, tags)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	// The seed is shown once and not stored: kumo verifies no codes.
	seed := base64.StdEncoding.EncodeToString([]byte(rand.Text() + rand.Text()))

	writeIAMXMLResponse(w, CreateVirtualMFADeviceResponse{
		CreateVirtualMFADeviceResult: CreateVirtualMFADeviceResult{
			VirtualMFADevice: NewVirtualMFADevice{SerialNumber: device.SerialNumber, Seed: seed, Tags: device.Tags},
		},
		ResponseMetadata: newMetadata(),
	})
}

// DeleteVirtualMFADevice handles the DeleteVirtualMFADevice action.
func (s *Service) DeleteVirtualMFADevice(w http.ResponseWriter, r *http.Request) {
	serial := getFormValue(r, "SerialNumber")
	if !checkParams(w, validateSerialNumber(serial)) {
		return
	}

	if err := s.storage.DeleteVirtualMFADevice(r.Context(), serial); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteVirtualMFADeviceResponse{ResponseMetadata: newMetadata()})
}

// EnableMFADevice handles the EnableMFADevice action.
func (s *Service) EnableMFADevice(w http.ResponseWriter, r *http.Request) {
	userName, serial := getFormValue(r, "UserName"), getFormValue(r, "SerialNumber")
	if !checkParams(w,
		validateName("UserName", userName),
		validateSerialNumber(serial),
		validateMFACode("AuthenticationCode1", getFormValue(r, "AuthenticationCode1")),
		validateMFACode("AuthenticationCode2", getFormValue(r, "AuthenticationCode2")),
	) {
		return
	}

	if err := s.storage.EnableMFADevice(r.Context(), userName, serial); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, EnableMFADeviceResponse{ResponseMetadata: newMetadata()})
}

// DeactivateMFADevice handles the DeactivateMFADevice action.
func (s *Service) DeactivateMFADevice(w http.ResponseWriter, r *http.Request) {
	serial := getFormValue(r, "SerialNumber")
	userName, userErr := s.requestUserName(r)

	if !checkParams(w, validateSerialNumber(serial), userErr) {
		return
	}

	if err := s.storage.DeactivateMFADevice(r.Context(), userName, serial); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeactivateMFADeviceResponse{ResponseMetadata: newMetadata()})
}

// ListMFADevices handles the ListMFADevices action.
func (s *Service) ListMFADevices(w http.ResponseWriter, r *http.Request) {
	userName, page, ok := s.userListParams(w, r)
	if !ok {
		return
	}

	devices, info, err := s.storage.ListMFADevices(r.Context(), userName, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListMFADevicesResponse{
		ListMFADevicesResult: ListMFADevicesResult{
			MFADevices: Members[AssignedMFADevice]{Items: devices}, IsTruncated: info.IsTruncated, Marker: info.Marker,
		},
		ResponseMetadata: newMetadata(),
	})
}

// TagMFADevice handles the TagMFADevice action.
func (s *Service) TagMFADevice(w http.ResponseWriter, r *http.Request) {
	if s.tagResource(w, r, mfaMember) {
		writeIAMXMLResponse(w, TagMFADeviceResponse{ResponseMetadata: newMetadata()})
	}
}

// UntagMFADevice handles the UntagMFADevice action.
func (s *Service) UntagMFADevice(w http.ResponseWriter, r *http.Request) {
	if s.untagResource(w, r, mfaMember) {
		writeIAMXMLResponse(w, UntagMFADeviceResponse{ResponseMetadata: newMetadata()})
	}
}

// ListMFADeviceTags handles the ListMFADeviceTags action.
func (s *Service) ListMFADeviceTags(w http.ResponseWriter, r *http.Request) {
	if tags, ok := s.listResourceTags(w, r, mfaMember); ok {
		writeIAMXMLResponse(w, ListMFADeviceTagsResponse{ListMFADeviceTagsResult: tags, ResponseMetadata: newMetadata()})
	}
}

// ListVirtualMFADevices handles the ListVirtualMFADevices action.
func (s *Service) ListVirtualMFADevices(w http.ResponseWriter, r *http.Request) {
	status := getFormValue(r, "AssignmentStatus")
	page, pageErr := pageRequestFrom(r)

	var statusErr *Error

	switch status {
	case "":
		status = assignmentAny
	case assignmentAssigned, assignmentUnassigned, assignmentAny:
	default:
		statusErr = validationFailure("AssignmentStatus", status, "Member must satisfy enum value set: [Assigned, Unassigned, Any]")
	}

	if !checkParams(w, statusErr, pageErr) {
		return
	}

	devices, info, err := s.storage.ListVirtualMFADevices(r.Context(), status, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListVirtualMFADevicesResponse{
		ListVirtualMFADevicesResult: ListVirtualMFADevicesResult{
			VirtualMFADevices: Members[VirtualMFADevice]{Items: devices}, IsTruncated: info.IsTruncated, Marker: info.Marker,
		},
		ResponseMetadata: newMetadata(),
	})
}
