package ecs

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"

	"github.com/sivchari/kumo/internal/service"
)

const (
	// maxListedSettings is how many account settings one page holds.
	maxListedSettings = 10

	settingTypeUser = "user"
)

// accountSetting is what ECS knows of an account setting.
type accountSetting struct {
	// fallback is the value while none was put.
	fallback string
	// values are those that can be put; a read-only setting has none.
	values []string
}

// accountSettings returns the account settings of ECS by name.
func accountSettings() map[string]accountSetting {
	toggle := []string{valueEnabled, valueDisabled}
	off := accountSetting{fallback: valueDisabled, values: toggle}
	on := accountSetting{fallback: valueEnabled, values: toggle}

	return map[string]accountSetting{
		"awsvpcTrunking":                  off,
		"containerInsights":               {fallback: valueDisabled, values: []string{valueEnabled, valueDisabled, valueEnhanced}},
		"containerInstanceLongArnFormat":  on,
		"defaultLogDriverMode":            {fallback: "non-blocking", values: []string{"blocking", "non-blocking"}},
		"dualStackIPv6":                   off,
		"fargateEventWindows":             off,
		"fargateFIPSMode":                 off,
		"fargateTaskRetirementWaitPeriod": {fallback: "7", values: []string{"0", "7", "14"}},
		"guardDutyActivate":               {fallback: "off"},
		"serviceLongArnFormat":            on,
		"tagResourceAuthorization":        {fallback: "on", values: []string{"on", "off", valueEnabled, valueDisabled}},
		"taskLongArnFormat":               on,
	}
}

// Setting is an account setting as a principal has it.
type Setting struct {
	Name         string `json:"name"`
	Value        string `json:"value"`
	PrincipalArn string `json:"principalArn"`
	Type         string `json:"type"`
}

// AccountSettingRequest represents a PutAccountSetting,
// PutAccountSettingDefault or DeleteAccountSetting request.
type AccountSettingRequest struct {
	Name         string `json:"name"`
	Value        string `json:"value,omitempty"`
	PrincipalArn string `json:"principalArn,omitempty"`
}

// AccountSettingResponse represents the response to such a request.
type AccountSettingResponse struct {
	Setting Setting `json:"setting"`
}

// ListAccountSettingsRequest represents a ListAccountSettings request.
type ListAccountSettingsRequest struct {
	Name              string `json:"name,omitempty"`
	Value             string `json:"value,omitempty"`
	PrincipalArn      string `json:"principalArn,omitempty"`
	EffectiveSettings bool   `json:"effectiveSettings,omitempty"`
	MaxResults        int    `json:"maxResults,omitempty"`
	NextToken         string `json:"nextToken,omitempty"`
}

// ListAccountSettingsResponse represents a ListAccountSettings response.
type ListAccountSettingsResponse struct {
	Settings  []Setting `json:"settings"`
	NextToken string    `json:"nextToken,omitempty"`
}

// rootArn is the principal of requests, as kumo does not tell users apart.
func rootArn() string {
	return fmt.Sprintf("arn:aws:iam::%s:root", service.AccountID())
}

// PutAccountSetting handles the PutAccountSetting action.
func (s *Service) PutAccountSetting(w http.ResponseWriter, r *http.Request) {
	s.putSetting(w, r, false)
}

// PutAccountSettingDefault handles the PutAccountSettingDefault action.
func (s *Service) PutAccountSettingDefault(w http.ResponseWriter, r *http.Request) {
	s.putSetting(w, r, true)
}

// putSetting puts the setting of one principal, or the default of all.
func (s *Service) putSetting(w http.ResponseWriter, r *http.Request, forAll bool) {
	var req AccountSettingRequest
	if !readRequest(w, r, &req) {
		return
	}

	if !slices.Contains(accountSettings()[req.Name].values, req.Value) {
		writeECSError(w, errInvalidParameter, "Invalid account setting: "+req.Name+"="+req.Value, http.StatusBadRequest)

		return
	}

	principal := cmp.Or(req.PrincipalArn, rootArn())
	stored := principal

	// The defaults of the account are kept under no principal.
	if forAll {
		principal, stored = rootArn(), ""
	}

	s.storage.PutAccountSetting(r.Context(), stored, req.Name, req.Value)

	writeJSONResponse(w, AccountSettingResponse{Setting: Setting{
		Name: req.Name, Value: req.Value, PrincipalArn: principal, Type: settingTypeUser,
	}})
}

// DeleteAccountSetting handles the DeleteAccountSetting action.
func (s *Service) DeleteAccountSetting(w http.ResponseWriter, r *http.Request) {
	var req AccountSettingRequest
	if !readRequest(w, r, &req) {
		return
	}

	if _, ok := accountSettings()[req.Name]; !ok {
		writeECSError(w, errInvalidParameter, "Invalid account setting: "+req.Name, http.StatusBadRequest)

		return
	}

	principal := cmp.Or(req.PrincipalArn, rootArn())
	value := s.storage.DeleteAccountSetting(r.Context(), principal, req.Name)

	writeJSONResponse(w, AccountSettingResponse{Setting: Setting{
		Name: req.Name, Value: value, PrincipalArn: principal, Type: settingTypeUser,
	}})
}

// ListAccountSettings handles the ListAccountSettings action.
func (s *Service) ListAccountSettings(w http.ResponseWriter, r *http.Request) {
	var req ListAccountSettingsRequest
	if !readRequest(w, r, &req) {
		return
	}

	if req.MaxResults < 0 || req.MaxResults > maxListedSettings {
		writeECSError(w, errInvalidParameter, "maxResults must be between 1 and 10", http.StatusBadRequest)

		return
	}

	principal := cmp.Or(req.PrincipalArn, rootArn())
	values := s.storage.AccountSettings(r.Context(), principal, req.EffectiveSettings)

	names := slices.DeleteFunc(slices.Sorted(maps.Keys(values)), func(name string) bool {
		return (req.Name != "" && name != req.Name) || (req.Value != "" && values[name] != req.Value)
	})

	page, next, err := pageOfArns(names, req.MaxResults, req.NextToken, maxListedSettings)
	if err != nil {
		handleECSError(w, err)

		return
	}

	response := ListAccountSettingsResponse{Settings: []Setting{}, NextToken: next}
	for _, name := range page {
		response.Settings = append(response.Settings, Setting{
			Name: name, Value: values[name], PrincipalArn: principal, Type: settingTypeUser,
		})
	}

	writeJSONResponse(w, response)
}

// PutAccountSetting keeps the value of a setting for the principal, "" being
// the default of all principals.
func (m *MemoryStorage) PutAccountSetting(_ context.Context, principal, name, value string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.Settings[principal] == nil {
		m.Settings[principal] = map[string]string{}
	}

	m.Settings[principal][name] = value

	m.saveLocked()
}

// DeleteAccountSetting removes what the principal put and returns it, or the
// value the principal has when it put none.
func (m *MemoryStorage) DeleteAccountSetting(_ context.Context, principal, name string) string {
	m.mu.Lock()
	defer m.mu.Unlock()

	value := m.settingLocked(principal, name)
	delete(m.Settings[principal], name)
	m.saveLocked()

	return value
}

// AccountSettings returns the values the principal put, or, when effective,
// the value it has of every setting.
func (m *MemoryStorage) AccountSettings(_ context.Context, principal string, effective bool) map[string]string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if !effective {
		return maps.Clone(m.Settings[principal])
	}

	values := map[string]string{}
	for name := range accountSettings() {
		values[name] = m.settingLocked(principal, name)
	}

	return values
}

// settingLocked returns the value the principal has of a setting. The caller
// must hold the lock.
func (m *MemoryStorage) settingLocked(principal, name string) string {
	return cmp.Or(m.Settings[principal][name], m.Settings[""][name], accountSettings()[name].fallback)
}
