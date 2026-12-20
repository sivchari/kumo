package ec2

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"

	"github.com/google/uuid"
)

// Instance attributes ModifyInstanceAttribute changes, in the lowerCamel form
// the AWS CLI and the legacy Attribute parameter spell them.
const (
	attrInstanceType          = "instanceType"
	attrGroupSet              = "groupSet"
	attrDisableAPITermination = "disableApiTermination"
	attrDisableAPIStop        = "disableApiStop"
	attrSourceDestCheck       = "sourceDestCheck"
	attrEbsOptimized          = "ebsOptimized"

	errCodeOperationNotPermitted = "OperationNotPermitted"
)

// instanceAttributeParams maps the request parameter that carries each
// supported attribute to the attribute. The attribute's value is the Value
// member of that parameter.
var instanceAttributeParams = map[string]string{
	"InstanceType.Value":          attrInstanceType,
	"DisableApiTermination.Value": attrDisableAPITermination,
	"DisableApiStop.Value":        attrDisableAPIStop,
	"SourceDestCheck.Value":       attrSourceDestCheck,
	"EbsOptimized.Value":          attrEbsOptimized,
}

// unsupportedInstanceAttributeParams are the parameters of attributes kumo
// does not model, which it refuses rather than accepts without effect.
var unsupportedInstanceAttributeParams = []string{
	"UserData.Value", "InstanceInitiatedShutdownBehavior.Value", "Kernel.Value", "Ramdisk.Value",
	"SriovNetSupport.Value", "EnaSupport.Value", "BlockDeviceMapping.1.DeviceName",
}

// instanceTypePattern is the shape of an instance type name such as "t3.micro".
var instanceTypePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*\.[a-z0-9-]+$`)

// InstanceAttributeUpdate is the one attribute a ModifyInstanceAttribute
// request changes. Value carries the instance type or the boolean as text;
// GroupIDs carries the security groups of a groupSet change.
type InstanceAttributeUpdate struct {
	Attribute string
	Value     string
	GroupIDs  []string
}

// XMLRebootInstancesResponse is the XML response for RebootInstances.
type XMLRebootInstancesResponse struct {
	XMLName   xml.Name `xml:"RebootInstancesResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLModifyInstanceAttributeResponse is the XML response for ModifyInstanceAttribute.
type XMLModifyInstanceAttributeResponse struct {
	XMLName   xml.Name `xml:"ModifyInstanceAttributeResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// RebootInstances reboots running instances. A reboot changes no state, so
// the call only checks that every instance can be rebooted. A terminated
// instance is skipped, as AWS ignores requests to reboot one.
func (m *MemoryStorage) RebootInstances(_ context.Context, instanceIDs []string) error {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, id := range instanceIDs {
		inst, ok := m.Instances[id]
		if !ok {
			return instanceNotFound(id)
		}

		switch inst.State.Code {
		case InstanceStateTerminated:
		case InstanceStateRunning, InstanceStatePending:
		default:
			return instanceStateError(id, "rebooted")
		}
	}

	return nil
}

// checkNotProtectedLocked refuses an action on an instance whose protection
// attribute is set. The check covers every instance before the action touches
// one. The caller must hold the lock.
func (m *MemoryStorage) checkNotProtectedLocked(instanceIDs []string, protected func(*Instance) bool, action, attribute string) error {
	for _, id := range instanceIDs {
		if inst, ok := m.Instances[id]; ok && protected(inst) {
			return &Error{
				Code: errCodeOperationNotPermitted,
				Message: fmt.Sprintf("The instance '%s' may not be %s. Modify its '%s' instance attribute and try again.",
					id, action, attribute),
			}
		}
	}

	return nil
}

// ModifyInstanceAttribute changes one attribute of an instance. The instance
// type and EBS optimization can only change while the instance is stopped.
func (m *MemoryStorage) ModifyInstanceAttribute(_ context.Context, instanceID string, update *InstanceAttributeUpdate) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	inst, ok := m.Instances[instanceID]
	if !ok {
		return instanceNotFound(instanceID)
	}

	if inst.State.Code == InstanceStateTerminated || inst.State.Code == InstanceStateShuttingDown {
		return instanceStateError(instanceID, "modified")
	}

	if err := m.applyInstanceAttributeLocked(inst, update); err != nil {
		return err
	}

	m.saveLocked()

	return nil
}

// applyInstanceAttributeLocked validates and applies the update. The caller
// must hold the lock.
func (m *MemoryStorage) applyInstanceAttributeLocked(inst *Instance, update *InstanceAttributeUpdate) error {
	switch update.Attribute {
	case attrInstanceType:
		if err := requireStopped(inst); err != nil {
			return err
		}

		if !instanceTypePattern.MatchString(update.Value) {
			return &Error{
				Code:    errInvalidParameter,
				Message: fmt.Sprintf("Invalid value '%s' for instanceType.", update.Value),
			}
		}

		inst.InstanceType = update.Value
	case attrGroupSet:
		groups, err := m.groupIdentifiersLocked(update.GroupIDs)
		if err != nil {
			return err
		}

		inst.SecurityGroups = groups
	case attrEbsOptimized:
		if err := requireStopped(inst); err != nil {
			return err
		}

		return setInstanceFlag(&inst.EbsOptimized, attrEbsOptimized, update.Value)
	case attrDisableAPITermination:
		return setInstanceFlag(&inst.DisableAPITermination, attrDisableAPITermination, update.Value)
	case attrDisableAPIStop:
		return setInstanceFlag(&inst.DisableAPIStop, attrDisableAPIStop, update.Value)
	case attrSourceDestCheck:
		enabled := !inst.SourceDestCheckDisabled
		if err := setInstanceFlag(&enabled, attrSourceDestCheck, update.Value); err != nil {
			return err
		}

		inst.SourceDestCheckDisabled = !enabled
	default:
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("The attribute '%s' cannot be modified", update.Attribute),
		}
	}

	return nil
}

// requireStopped refuses a change that only a stopped instance accepts.
func requireStopped(inst *Instance) error {
	if inst.State.Code == InstanceStateStopped {
		return nil
	}

	return &Error{
		Code:    errCodeIncorrectInstanceState,
		Message: fmt.Sprintf("The instance '%s' is not in the 'stopped' state.", inst.InstanceID),
	}
}

// setInstanceFlag stores a boolean attribute given as text.
func setInstanceFlag(dst *bool, attribute, value string) error {
	b, err := strconv.ParseBool(value)
	if err != nil {
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Invalid value '%s' for %s. Expecting 'true' or 'false'.", value, attribute),
		}
	}

	*dst = b

	return nil
}

// groupIdentifiersLocked resolves security group IDs, all of which must exist.
// The caller must hold the lock.
func (m *MemoryStorage) groupIdentifiersLocked(ids []string) ([]GroupIdentifier, error) {
	groups := make([]GroupIdentifier, 0, len(ids))

	for _, id := range ids {
		sg, ok := m.SecurityGroups[id]
		if !ok {
			return nil, &Error{
				Code:    errCodeInvalidGroupNotFound,
				Message: fmt.Sprintf("The security group '%s' does not exist", id),
			}
		}

		groups = append(groups, GroupIdentifier{GroupID: sg.GroupID, GroupName: sg.GroupName})
	}

	return groups, nil
}

// RebootInstances handles the RebootInstances action. DryRun is not
// supported.
func (s *Service) RebootInstances(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	ids := parseIndexedListFromForm(r.Form, "InstanceId")
	if !requireEC2Parameter(w, len(ids) == 0, "InstanceId") {
		return
	}

	if err := s.storage.RebootInstances(r.Context(), slices.Compact(slices.Sorted(slices.Values(ids)))); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLRebootInstancesResponse{Xmlns: ec2XMLNS, RequestID: uuid.New().String(), Return: true})
}

// ModifyInstanceAttribute handles the ModifyInstanceAttribute action.
// Honoured, one per call: InstanceType.Value, GroupId.N, DisableApiTermination.Value,
// DisableApiStop.Value, SourceDestCheck.Value and EbsOptimized.Value, or the
// legacy Attribute and Value pair. The attributes DescribeInstances does not
// report (UserData, InstanceInitiatedShutdownBehavior, Kernel, Ramdisk,
// SriovNetSupport, EnaSupport, BlockDeviceMapping) are refused, and so is
// DryRun.
func (s *Service) ModifyInstanceAttribute(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	instanceID := r.Form.Get("InstanceId")
	if !requireEC2Parameter(w, instanceID == "", "InstanceId") {
		return
	}

	update, err := parseInstanceAttributeUpdate(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	if err := s.storage.ModifyInstanceAttribute(r.Context(), instanceID, update); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLModifyInstanceAttributeResponse{Xmlns: ec2XMLNS, RequestID: uuid.New().String(), Return: true})
}

// parseInstanceAttributeUpdate reads the one attribute a request changes.
func parseInstanceAttributeUpdate(form url.Values) (*InstanceAttributeUpdate, error) {
	var found []*InstanceAttributeUpdate

	for param, attr := range instanceAttributeParams {
		if form.Has(param) {
			found = append(found, &InstanceAttributeUpdate{Attribute: attr, Value: form.Get(param)})
		}
	}

	groups := parseIndexedListFromForm(form, "GroupId")

	if attr := form.Get("Attribute"); attr != "" {
		found = append(found, &InstanceAttributeUpdate{Attribute: attr, Value: form.Get("Value"), GroupIDs: groups})
	} else if len(groups) > 0 {
		found = append(found, &InstanceAttributeUpdate{Attribute: attrGroupSet, GroupIDs: groups})
	}

	for _, param := range unsupportedInstanceAttributeParams {
		if form.Has(param) {
			return nil, &Error{
				Code:    errInvalidParameter,
				Message: fmt.Sprintf("The parameter %s is not supported", param),
			}
		}
	}

	switch len(found) {
	case 0:
		return nil, &Error{Code: errCodeInvalidParameterCombination, Message: "No attribute was specified"}
	case 1:
		return found[0], nil
	}

	return nil, &Error{
		Code:    errCodeInvalidParameterCombination,
		Message: "Only one attribute can be modified per request",
	}
}
