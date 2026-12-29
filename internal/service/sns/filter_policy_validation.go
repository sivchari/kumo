package sns

import (
	"errors"
	"fmt"

	"github.com/sivchari/kumo/internal/eventpattern"
)

// The quotas of one filter policy.
// See https://docs.aws.amazon.com/sns/latest/dg/subscription-filter-policy-constraints.html
const (
	maxFilterPolicyKeys         = 5
	maxFilterPolicyCombinations = 150
)

// The request member that the wording of a refusal names before the attribute:
// Subscribe takes a map of attributes, SetSubscriptionAttributes one of them.
const (
	inAttributesMember = "Attributes Reason: "
	namedAttribute     = ""
)

var errNestedFilterPolicy = errors.New("nested filter policy")

// validateFilterAttributes returns an InvalidParameter error if SNS refuses the
// FilterPolicy and FilterPolicyScope that a subscription would hold. The two
// constrain each other, so they are checked together. An empty value or "{}"
// removes a policy.
func validateFilterAttributes(member string, attributes map[string]string) error {
	invalid := func(format string, args ...any) error {
		return &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: " + fmt.Sprintf(format, args...)}
	}

	scope := attributes[subscriptionAttrFilterPolicyScope]
	if scope != "" && scope != filterScopeAttributes && scope != filterScopeBody {
		return invalid("%s: Invalid value [%s]. Please use either %s or %s",
			subscriptionAttrFilterPolicyScope, scope, filterScopeBody, filterScopeAttributes)
	}

	policy := attributes[subscriptionAttrFilterPolicy]
	if policy == "" {
		return nil
	}

	err := checkFilterPolicy(policy, scope == filterScopeBody)

	switch {
	case errors.Is(err, errNestedFilterPolicy):
		return invalid("Filter policy scope %s does not support nested filter policy", filterScopeAttributes)
	case err != nil:
		return invalid("%s%s: %s", member, subscriptionAttrFilterPolicy, err.Error())
	}

	return nil
}

// checkFilterPolicy returns why a filter policy cannot be applied. Only a
// policy of the message body may nest.
func checkFilterPolicy(text string, nesting bool) error {
	policy, err := eventpattern.Parse(text)
	if err != nil {
		return fmt.Errorf("%w", err)
	}

	if len(policy) == 0 {
		return nil
	}

	check := filterPolicyCheck{nesting: nesting}

	combinations, err := check.object(policy, 1)
	if err != nil {
		return err
	}

	if check.keys > maxFilterPolicyKeys {
		return fmt.Errorf("a filter policy can not have more than %d keys", maxFilterPolicyKeys)
	}

	if combinations > maxFilterPolicyCombinations {
		return errors.New("the filter policy is too complex")
	}

	return nil
}

// filterPolicyCheck walks a filter policy, counting the keys that have values.
type filterPolicyCheck struct {
	nesting bool
	keys    int
}

// object returns the number of combinations of values of a policy object at
// level, capped just above the quota.
func (c *filterPolicyCheck) object(policy map[string]any, level int) (int, error) {
	if len(policy) == 0 {
		return 0, eventpattern.ErrEmptyObject
	}

	combinations := 1

	for name, condition := range policy {
		count, err := c.property(name, condition, level)
		if err != nil {
			return 0, err
		}

		combinations = min(combinations*count, maxFilterPolicyCombinations+1)
	}

	return combinations, nil
}

// property returns the number of combinations of one key of a policy object.
// Each value counts as many times as the level its key is nested at, and the
// alternatives of an $or add up.
func (c *filterPolicyCheck) property(name string, condition any, level int) (int, error) {
	if name == eventpattern.OrOperator {
		if alternatives, ok := eventpattern.OrAlternatives(condition); ok {
			return c.alternatives(alternatives, level)
		}
	}

	switch condition := condition.(type) {
	case map[string]any:
		if !c.nesting {
			return 0, errNestedFilterPolicy
		}

		return c.object(condition, level+1)
	case []any:
		if len(condition) == 0 {
			return 0, eventpattern.ErrEmptyArray
		}

		c.keys++

		for _, element := range condition {
			if err := eventpattern.CheckElement(element); err != nil {
				return 0, fmt.Errorf("%w", err)
			}
		}

		return min(len(condition)*level, maxFilterPolicyCombinations+1), nil
	}

	return 0, fmt.Errorf("%q must be an object or an array", name)
}

func (c *filterPolicyCheck) alternatives(alternatives []map[string]any, level int) (int, error) {
	combinations := 0

	for _, alternative := range alternatives {
		count, err := c.object(alternative, level)
		if err != nil {
			return 0, err
		}

		combinations = min(combinations+count, maxFilterPolicyCombinations+1)
	}

	return combinations, nil
}
