package ecr

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// The values that the members of a lifecycle policy take.
const (
	ruleTagged   = "tagged"
	ruleUntagged = "untagged"
	ruleAny      = "any"

	countImageCountMoreThan     = "imageCountMoreThan"
	countSinceImagePushed       = "sinceImagePushed"
	countSinceImagePulled       = "sinceImagePulled"
	countSinceImageTransitioned = "sinceImageTransitioned"
	countUnitDays               = "days"

	storageClassStandard = "standard"
	storageClassArchive  = "archive"

	actionExpire     = "expire"
	actionTransition = "transition"
)

// The limits of a lifecycle policy.
const (
	minLifecyclePolicyLength = 100
	maxLifecyclePolicyLength = 30720
	maxTagPatternWildcards   = 4
)

// lifecycleRule is a rule of a lifecycle policy.
type lifecycleRule struct {
	RulePriority int                `json:"rulePriority"`
	Selection    lifecycleSelection `json:"selection"`
	Action       lifecycleAction    `json:"action"`
}

// lifecycleSelection names the images that a rule acts on.
type lifecycleSelection struct {
	TagStatus      string   `json:"tagStatus"`
	TagPrefixList  []string `json:"tagPrefixList"`
	TagPatternList []string `json:"tagPatternList"`
	StorageClass   string   `json:"storageClass"`
	CountType      string   `json:"countType"`
	CountUnit      string   `json:"countUnit"`
	CountNumber    int      `json:"countNumber"`
}

// lifecycleAction is what a rule does with the images it selects.
type lifecycleAction struct {
	Type               string `json:"type"`
	TargetStorageClass string `json:"targetStorageClass"`
}

// invalidLifecyclePolicy is the error for a policy that breaks a rule of the
// format.
func invalidLifecyclePolicy(format string, args ...any) error {
	return invalidParameter("lifecyclePolicyText",
		"Lifecycle policy validation failure: "+fmt.Sprintf(format, args...))
}

// spelled sets *value to the one of the allowed values that it equals without
// regard to case, and reports whether there is one.
func spelled(value *string, allowed ...string) bool {
	i := slices.IndexFunc(allowed, func(a string) bool { return strings.EqualFold(a, *value) })
	if i < 0 {
		return false
	}

	*value = allowed[i]

	return true
}

// parseLifecyclePolicy returns the rules of the policy in the order of their
// priority, or the InvalidParameterException of a policy that ECR refuses.
// https://docs.aws.amazon.com/AmazonECR/latest/userguide/lifecycle_policy_parameters.html
func parseLifecyclePolicy(text string) ([]lifecycleRule, error) {
	if n := utf8.RuneCountInString(text); n < minLifecyclePolicyLength || n > maxLifecyclePolicyLength {
		return nil, invalidLifecyclePolicy("the policy must have %d to %d characters",
			minLifecyclePolicyLength, maxLifecyclePolicyLength)
	}

	var policy struct {
		Rules []lifecycleRule `json:"rules"`
	}

	if err := json.Unmarshal([]byte(text), &policy); err != nil {
		return nil, invalidLifecyclePolicy("the policy is not a JSON object of rules")
	}

	if len(policy.Rules) == 0 {
		return nil, invalidLifecyclePolicy("rules must hold at least one rule")
	}

	for i := range policy.Rules {
		if err := policy.Rules[i].check(); err != nil {
			return nil, err
		}
	}

	slices.SortStableFunc(policy.Rules, func(a, b lifecycleRule) int {
		return cmp.Compare(a.RulePriority, b.RulePriority)
	})

	return policy.Rules, checkRuleSet(policy.Rules)
}

// check refuses a rule whose members do not fit each other, and spells its
// values as the documentation does.
func (r *lifecycleRule) check() error {
	if r.RulePriority < 1 {
		return invalidLifecyclePolicy("rulePriority must be at least 1")
	}

	if err := r.Selection.check(); err != nil {
		return err
	}

	switch {
	case !spelled(&r.Action.Type, actionExpire, actionTransition):
		return invalidLifecyclePolicy("action.type must be expire or transition")
	case r.Action.Type == actionExpire && r.Action.TargetStorageClass != "":
		return invalidLifecyclePolicy("targetStorageClass is only for the action transition")
	case r.Action.Type == actionTransition && !spelled(&r.Action.TargetStorageClass, storageClassArchive):
		return invalidLifecyclePolicy("the action transition needs the targetStorageClass archive")
	case r.Selection.CountType == countSinceImageTransitioned && r.Action.Type != actionExpire:
		return invalidLifecyclePolicy("countType sinceImageTransitioned needs the action expire")
	}

	return nil
}

// check refuses a selection whose members do not fit each other, and spells its
// values as the documentation does.
func (s *lifecycleSelection) check() error {
	if !spelled(&s.TagStatus, ruleTagged, ruleUntagged, ruleAny) {
		return invalidLifecyclePolicy("tagStatus must be tagged, untagged or any")
	}

	if err := s.checkTagLists(); err != nil {
		return err
	}

	if !spelled(&s.CountType, countImageCountMoreThan, countSinceImagePushed, countSinceImagePulled,
		countSinceImageTransitioned) {
		return invalidLifecyclePolicy("unknown countType")
	}

	if s.CountNumber < 1 {
		return invalidLifecyclePolicy("countNumber must be at least 1")
	}

	if s.CountType == countImageCountMoreThan && s.CountUnit != "" {
		return invalidLifecyclePolicy("countUnit is not for the countType imageCountMoreThan")
	}

	if s.CountType != countImageCountMoreThan && !spelled(&s.CountUnit, countUnitDays) {
		return invalidLifecyclePolicy("countType %s needs the countUnit days", s.CountType)
	}

	return s.checkStorageClass()
}

// checkTagLists refuses tag lists that do not fit the tag status.
func (s *lifecycleSelection) checkTagLists() error {
	prefixes, patterns := len(s.TagPrefixList) > 0, len(s.TagPatternList) > 0

	if s.TagStatus != ruleTagged && (prefixes || patterns) {
		return invalidLifecyclePolicy("tagPrefixList and tagPatternList are only for the tagStatus tagged")
	}

	if s.TagStatus == ruleTagged && prefixes == patterns {
		return invalidLifecyclePolicy("the tagStatus tagged needs one of tagPrefixList and tagPatternList")
	}

	for _, pattern := range s.TagPatternList {
		if strings.Count(pattern, "*") > maxTagPatternWildcards {
			return invalidLifecyclePolicy("a tag pattern takes at most %d wildcards", maxTagPatternWildcards)
		}
	}

	return nil
}

// checkStorageClass refuses a storage class that does not fit the count type.
// Only images counted since their transition are archived ones.
func (s *lifecycleSelection) checkStorageClass() error {
	if s.StorageClass == "" {
		s.StorageClass = storageClassStandard
	}

	want := storageClassStandard
	if s.CountType == countSinceImageTransitioned {
		want = storageClassArchive
	}

	if !spelled(&s.StorageClass, want) {
		return invalidLifecyclePolicy("countType %s needs the storageClass %s", s.CountType, want)
	}

	return nil
}

// checkRuleSet refuses rules, ordered by priority, that do not fit each other.
func checkRuleSet(rules []lifecycleRule) error {
	priorities := map[int]bool{}
	// Rules of different storage classes select from different images.
	untagged := map[string]bool{}
	catchAll := map[string]bool{}
	tagLists := map[string]bool{}

	for i := range rules {
		rule := &rules[i]
		class := rule.Selection.StorageClass

		if priorities[rule.RulePriority] {
			return invalidLifecyclePolicy("rulePriority must be unique")
		}

		priorities[rule.RulePriority] = true

		if catchAll[class] {
			return invalidLifecyclePolicy("the rule with the tagStatus any must have the highest rulePriority")
		}

		switch rule.Selection.TagStatus {
		case ruleAny:
			catchAll[class] = true
		case ruleUntagged:
			if untagged[class] {
				return invalidLifecyclePolicy("only one rule can select untagged images")
			}

			untagged[class] = true
		default:
			tags := fmt.Sprintf("%q %q %q", class,
				slices.Sorted(slices.Values(rule.Selection.TagPrefixList)),
				slices.Sorted(slices.Values(rule.Selection.TagPatternList)))
			if tagLists[tags] {
				return invalidLifecyclePolicy("two rules cannot have the same tags")
			}

			tagLists[tags] = true
		}
	}

	return nil
}
