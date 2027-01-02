package iam

import (
	"net/url"
	"strings"
)

// encodePolicyDocument URL-encodes a policy document the way IAM reports it
// (RFC 3986: only unreserved characters stay literal, a space is %20).
func encodePolicyDocument(document string) string {
	return strings.ReplaceAll(url.QueryEscape(document), "+", "%20")
}

// encodeRole returns a copy of role whose trust policy is URL-encoded for a
// response. The stored role is left untouched.
func encodeRole(role *Role) Role {
	out := *role
	out.AssumeRolePolicyDocument = encodePolicyDocument(out.AssumeRolePolicyDocument)

	return out
}

// encodeRoles is encodeRole for a list.
func encodeRoles(roles []Role) []Role {
	if roles == nil {
		return nil
	}

	encoded := make([]Role, len(roles))
	for i := range roles {
		encoded[i] = encodeRole(&roles[i])
	}

	return encoded
}

// encodeInstanceProfile returns a copy of profile whose embedded roles carry
// URL-encoded trust policies.
func encodeInstanceProfile(profile *InstanceProfile) InstanceProfile {
	out := *profile
	out.Roles = encodeRoles(out.Roles)

	return out
}

// encodeInstanceProfiles is encodeInstanceProfile for a list, which also leaves
// out the tags, as IAM listings do.
func encodeInstanceProfiles(profiles []InstanceProfile) []InstanceProfile {
	if profiles == nil {
		return nil
	}

	encoded := make([]InstanceProfile, len(profiles))
	for i := range profiles {
		encoded[i] = encodeInstanceProfile(&profiles[i])
		encoded[i].Tags = nil
	}

	return encoded
}
