package iam

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// awsManagedPolicyPattern matches the ARN of an AWS managed policy. kumo keeps
// no catalog of them, so every well-formed ARN stands for one that can be
// attached.
var awsManagedPolicyPattern = regexp.MustCompile(`^arn:aws:iam::aws:policy/([\x21-\x7E]+/)?[\w+=,.@-]{1,128}$`)

// attachLocked attaches the policy at arn to an identity that takes limit
// managed policies, and answers missing when there is no such policy; the
// caller must hold s.mu.
func (s *MemoryStorage) attachLocked(attached *[]AttachedPolicy, arn, quota string, limit int, missing *Error) error {
	policy, customer := s.Policies[arn]
	if !customer && !awsManagedPolicyPattern.MatchString(arn) {
		return missing
	}

	if attachmentIndex(*attached, arn) >= 0 {
		return nil
	}

	if len(*attached) >= limit {
		return policiesQuotaExceeded(quota, limit)
	}

	name := arn[strings.LastIndexByte(arn, '/')+1:]

	if customer {
		name = policy.PolicyName
		policy.AttachmentCount++
	}

	*attached = append(*attached, AttachedPolicy{PolicyName: name, PolicyArn: arn})

	s.saveLocked()

	return nil
}

// detachLocked detaches the policy at arn. It answers missing when there is no
// such policy and notAttached when the identity does not have it; the caller
// must hold s.mu.
func (s *MemoryStorage) detachLocked(attached *[]AttachedPolicy, arn string, missing, notAttached *Error) error {
	policy, customer := s.Policies[arn]
	if !customer && !awsManagedPolicyPattern.MatchString(arn) {
		return missing
	}

	i := attachmentIndex(*attached, arn)
	if i < 0 {
		return notAttached
	}

	*attached = slices.Delete(*attached, i, i+1)

	if customer {
		policy.AttachmentCount--
	}

	s.saveLocked()

	return nil
}

// noSuchPolicy reports that no policy has the ARN.
func noSuchPolicy(arn string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("Policy %s does not exist.", arn)}
}

func attachmentIndex(attached []AttachedPolicy, arn string) int {
	return slices.IndexFunc(attached, func(ap AttachedPolicy) bool { return ap.PolicyArn == arn })
}
