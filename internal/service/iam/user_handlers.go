package iam

import (
	"net/http"
	"strings"
	"unicode"
)

const (
	maxUserNameLength = 64
	maxRoleNameLength = 64

	minMaxSigninSessionDuration = 3600
	maxMaxSigninSessionDuration = 7776000

	// The password policy IAM applies to an account that has not set its own.
	minPasswordLength      = 8
	minPasswordCharClasses = 3
	passwordSymbols        = "!@#$%^&*()_+-=[]{}|'"

	errPasswordPolicy = "PasswordPolicyViolation"
)

// errUserNameRequired is the failure for an operation that IAM would apply to
// the calling user when UserName is left out; kumo has no calling user.
func errUserNameRequired() *Error {
	return &Error{Code: errValidation, Message: "Must specify userName when calling with non-User credentials"}
}

// checkPasswordPolicy applies the default IAM password policy: at least eight
// characters drawn from at least three of the four character classes.
func checkPasswordPolicy(password string) *Error {
	classes := map[string]bool{}

	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			classes["upper"] = true
		case unicode.IsLower(r):
			classes["lower"] = true
		case unicode.IsDigit(r):
			classes["digit"] = true
		case strings.ContainsRune(passwordSymbols, r):
			classes["symbol"] = true
		}
	}

	if len([]rune(password)) < minPasswordLength || len(classes) < minPasswordCharClasses {
		return &Error{Code: errPasswordPolicy, Message: "Password does not conform to the account password policy."}
	}

	return nil
}

// optionalString returns nil for an empty value, so that an omitted member can
// be told apart from one that is set.
func optionalString(v string) *string {
	if v == "" {
		return nil
	}

	return &v
}

// loginProfileUserName reads the UserName of a login profile call.
func loginProfileUserName(r *http.Request) (string, *Error) {
	name := getFormValue(r, "UserName")
	if name == "" {
		return "", errUserNameRequired()
	}

	return name, validateNameMax("UserName", name, maxUserNameLength)
}

// UpdateUser handles the UpdateUser action.
func (s *Service) UpdateUser(w http.ResponseWriter, r *http.Request) {
	userName, newPath, newName := getFormValue(r, "UserName"), getFormValue(r, "NewPath"), getFormValue(r, "NewUserName")

	if !checkParams(w,
		validateName("UserName", userName),
		validatePath("NewPath", newPath),
		validateOptionalNameMax("NewUserName", newName, maxUserNameLength),
	) {
		return
	}

	if err := s.storage.UpdateUser(r.Context(), userName, optionalString(newPath), optionalString(newName)); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UpdateUserResponse{ResponseMetadata: newMetadata()})
}

// PutUserPolicy handles the PutUserPolicy action.
func (s *Service) PutUserPolicy(w http.ResponseWriter, r *http.Request) {
	userName, policyName := getFormValue(r, "UserName"), getFormValue(r, "PolicyName")
	document := getFormValue(r, "PolicyDocument")

	if !checkParams(w,
		validateName("UserName", userName),
		validateName("PolicyName", policyName),
		validatePolicyDocument(document),
	) {
		return
	}

	if err := s.storage.PutUserPolicy(r.Context(), userName, policyName, document); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, PutUserPolicyResponse{ResponseMetadata: newMetadata()})
}

// GetUserPolicy handles the GetUserPolicy action.
func (s *Service) GetUserPolicy(w http.ResponseWriter, r *http.Request) {
	userName, policyName := getFormValue(r, "UserName"), getFormValue(r, "PolicyName")
	if !checkParams(w, validateName("UserName", userName), validateName("PolicyName", policyName)) {
		return
	}

	policy, err := s.storage.GetUserPolicy(r.Context(), userName, policyName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetUserPolicyResponse{
		GetUserPolicyResult: GetUserPolicyResult{
			UserName:       policy.UserName,
			PolicyName:     policy.PolicyName,
			PolicyDocument: encodePolicyDocument(policy.PolicyDocument),
		},
		ResponseMetadata: newMetadata(),
	})
}

// DeleteUserPolicy handles the DeleteUserPolicy action.
func (s *Service) DeleteUserPolicy(w http.ResponseWriter, r *http.Request) {
	userName, policyName := getFormValue(r, "UserName"), getFormValue(r, "PolicyName")
	if !checkParams(w, validateName("UserName", userName), validateName("PolicyName", policyName)) {
		return
	}

	if err := s.storage.DeleteUserPolicy(r.Context(), userName, policyName); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteUserPolicyResponse{ResponseMetadata: newMetadata()})
}

// ListUserPolicies handles the ListUserPolicies action.
func (s *Service) ListUserPolicies(w http.ResponseWriter, r *http.Request) {
	userName := getFormValue(r, "UserName")
	page, pageErr := pageRequestFrom(r)

	if !checkParams(w, validateName("UserName", userName), pageErr) {
		return
	}

	names, info, err := s.storage.ListUserPolicies(r.Context(), userName, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListUserPoliciesResponse{
		ListUserPoliciesResult: ListUserPoliciesResult{PolicyNames: Members[string]{Items: names}, IsTruncated: info.IsTruncated, Marker: info.Marker},
		ResponseMetadata:       newMetadata(),
	})
}

// ListAttachedUserPolicies handles the ListAttachedUserPolicies action.
func (s *Service) ListAttachedUserPolicies(w http.ResponseWriter, r *http.Request) {
	userName, pathPrefix := getFormValue(r, "UserName"), getFormValue(r, "PathPrefix")
	page, pageErr := pageRequestFrom(r)

	if !checkParams(w, validateNameMax("UserName", userName, maxUserNameLength), validatePathPrefix(pathPrefix), pageErr) {
		return
	}

	attached, info, err := s.storage.ListAttachedUserPolicies(r.Context(), userName, pathPrefix, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListAttachedUserPoliciesResponse{
		ListAttachedUserPoliciesResult: ListAttachedUserPoliciesResult{
			AttachedPolicies: Members[AttachedPolicy]{Items: attached},
			IsTruncated:      info.IsTruncated,
			Marker:           info.Marker,
		},
		ResponseMetadata: newMetadata(),
	})
}

// TagUser handles the TagUser action.
func (s *Service) TagUser(w http.ResponseWriter, r *http.Request) {
	userName, tags := getFormValue(r, "UserName"), parseTags(r)
	if !checkParams(w, validateName("UserName", userName), validateTags(tags)) {
		return
	}

	if err := s.storage.TagUser(r.Context(), userName, tags); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, TagUserResponse{ResponseMetadata: newMetadata()})
}

// UntagUser handles the UntagUser action.
func (s *Service) UntagUser(w http.ResponseWriter, r *http.Request) {
	userName, keys := getFormValue(r, "UserName"), parseStringList(r, "TagKeys")
	if !checkParams(w, validateName("UserName", userName), validateTagKeys(keys)) {
		return
	}

	if err := s.storage.UntagUser(r.Context(), userName, keys); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UntagUserResponse{ResponseMetadata: newMetadata()})
}

// ListUserTags handles the ListUserTags action.
func (s *Service) ListUserTags(w http.ResponseWriter, r *http.Request) {
	userName := getFormValue(r, "UserName")
	page, pageErr := pageRequestFrom(r)

	if !checkParams(w, validateName("UserName", userName), pageErr) {
		return
	}

	tags, info, err := s.storage.ListUserTags(r.Context(), userName, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListUserTagsResponse{
		ListUserTagsResult: ListUserTagsResult{Tags: Members[Tag]{Items: tags}, IsTruncated: info.IsTruncated, Marker: info.Marker},
		ResponseMetadata:   newMetadata(),
	})
}

// UntagRole handles the UntagRole action.
func (s *Service) UntagRole(w http.ResponseWriter, r *http.Request) {
	roleName, keys := getFormValue(r, "RoleName"), parseStringList(r, "TagKeys")
	if !checkParams(w, validateNameMax("RoleName", roleName, maxRoleNameLength), validateTagKeys(keys)) {
		return
	}

	if err := s.storage.UntagRole(r.Context(), roleName, keys); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UntagRoleResponse{ResponseMetadata: newMetadata()})
}

// ListRoleTags handles the ListRoleTags action.
func (s *Service) ListRoleTags(w http.ResponseWriter, r *http.Request) {
	roleName := getFormValue(r, "RoleName")
	page, pageErr := pageRequestFrom(r)

	if !checkParams(w, validateNameMax("RoleName", roleName, maxRoleNameLength), pageErr) {
		return
	}

	tags, info, err := s.storage.ListRoleTags(r.Context(), roleName, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListRoleTagsResponse{
		ListRoleTagsResult: ListRoleTagsResult{Tags: Members[Tag]{Items: tags}, IsTruncated: info.IsTruncated, Marker: info.Marker},
		ResponseMetadata:   newMetadata(),
	})
}

// CreateLoginProfile handles the CreateLoginProfile action.
func (s *Service) CreateLoginProfile(w http.ResponseWriter, r *http.Request) {
	userName, nameErr := loginProfileUserName(r)
	password := getFormValue(r, "Password")
	resetRequired, resetErr := parseOptionalBool("PasswordResetRequired", getFormValue(r, "PasswordResetRequired"))
	duration, durationErr := parseOptionalRange("MaxSigninSessionDuration", getFormValue(r, "MaxSigninSessionDuration"),
		minMaxSigninSessionDuration, maxMaxSigninSessionDuration)

	if !checkParams(w, nameErr, validatePassword(password), resetErr, durationErr) {
		return
	}

	// The user is resolved before the password policy so that a missing user is
	// reported even for a weak password.
	if _, err := s.storage.GetUser(r.Context(), userName); err != nil {
		handleIAMError(w, err)

		return
	}

	if !checkParams(w, checkPasswordPolicy(password)) {
		return
	}

	profile, err := s.storage.CreateLoginProfile(r.Context(), userName, resetRequired != nil && *resetRequired, duration)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreateLoginProfileResponse{
		CreateLoginProfileResult: CreateLoginProfileResult{LoginProfile: *profile},
		ResponseMetadata:         newMetadata(),
	})
}

// GetLoginProfile handles the GetLoginProfile action.
func (s *Service) GetLoginProfile(w http.ResponseWriter, r *http.Request) {
	userName, nameErr := loginProfileUserName(r)
	if !checkParams(w, nameErr) {
		return
	}

	profile, err := s.storage.GetLoginProfile(r.Context(), userName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetLoginProfileResponse{
		GetLoginProfileResult: GetLoginProfileResult{LoginProfile: *profile},
		ResponseMetadata:      newMetadata(),
	})
}

// UpdateLoginProfile handles the UpdateLoginProfile action.
func (s *Service) UpdateLoginProfile(w http.ResponseWriter, r *http.Request) {
	userName, nameErr := loginProfileUserName(r)
	password := getFormValue(r, "Password")
	resetRequired, resetErr := parseOptionalBool("PasswordResetRequired", getFormValue(r, "PasswordResetRequired"))
	duration, durationErr := parseOptionalRange("MaxSigninSessionDuration", getFormValue(r, "MaxSigninSessionDuration"),
		minMaxSigninSessionDuration, maxMaxSigninSessionDuration)
	clearDuration, clearErr := parseOptionalBool("ResetMaxSigninSessionDuration", getFormValue(r, "ResetMaxSigninSessionDuration"))

	var passwordErr *Error
	if password != "" {
		passwordErr = validatePassword(password)
	}

	if !checkParams(w, nameErr, passwordErr, resetErr, durationErr, clearErr) {
		return
	}

	reset := clearDuration != nil && *clearDuration
	if reset && duration != nil {
		writeIAMError(w, errInvalidInput, "MaxSigninSessionDuration and ResetMaxSigninSessionDuration cannot be specified together.", http.StatusBadRequest)

		return
	}

	// The profile is resolved before the password policy so that a missing
	// profile is reported even for a weak password.
	if _, err := s.storage.GetLoginProfile(r.Context(), userName); err != nil {
		handleIAMError(w, err)

		return
	}

	if password != "" && !checkParams(w, checkPasswordPolicy(password)) {
		return
	}

	update := LoginProfileUpdate{
		PasswordResetRequired:         resetRequired,
		MaxSigninSessionDuration:      duration,
		ResetMaxSigninSessionDuration: reset,
	}

	if err := s.storage.UpdateLoginProfile(r.Context(), userName, update); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UpdateLoginProfileResponse{ResponseMetadata: newMetadata()})
}

// DeleteLoginProfile handles the DeleteLoginProfile action.
func (s *Service) DeleteLoginProfile(w http.ResponseWriter, r *http.Request) {
	userName, nameErr := loginProfileUserName(r)
	if !checkParams(w, nameErr) {
		return
	}

	if err := s.storage.DeleteLoginProfile(r.Context(), userName); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteLoginProfileResponse{ResponseMetadata: newMetadata()})
}

// UpdateAccessKey handles the UpdateAccessKey action.
func (s *Service) UpdateAccessKey(w http.ResponseWriter, r *http.Request) {
	userName, accessKeyID, status := getFormValue(r, "UserName"), getFormValue(r, "AccessKeyId"), getFormValue(r, "Status")

	var statusErr *Error

	switch status {
	case "":
		statusErr = missingParam("Status")
	case accessKeyActive, accessKeyStatusInactive, accessKeyStatusExpired:
	default:
		statusErr = validationFailure("Status", status, "Member must satisfy enum value set: [Active, Inactive, Expired]")
	}

	if !checkParams(w, validateOptionalNameMax("UserName", userName, maxNameLength), validateAccessKeyID(accessKeyID), statusErr) {
		return
	}

	if err := s.storage.UpdateAccessKey(r.Context(), userName, accessKeyID, status); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UpdateAccessKeyResponse{ResponseMetadata: newMetadata()})
}

// GetAccessKeyLastUsed handles the GetAccessKeyLastUsed action.
func (s *Service) GetAccessKeyLastUsed(w http.ResponseWriter, r *http.Request) {
	accessKeyID := getFormValue(r, "AccessKeyId")
	if !checkParams(w, validateAccessKeyID(accessKeyID)) {
		return
	}

	userName, lastUsed, err := s.storage.GetAccessKeyLastUsed(r.Context(), accessKeyID)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetAccessKeyLastUsedResponse{
		GetAccessKeyLastUsedResult: GetAccessKeyLastUsedResult{UserName: userName, AccessKeyLastUsed: lastUsed},
		ResponseMetadata:           newMetadata(),
	})
}
