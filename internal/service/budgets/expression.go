package budgets

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxFilterValueLength    = 1024
	maxIdentityFilterValues = 200

	matchEquals        = "EQUALS"
	matchAbsent        = "ABSENT"
	matchCaseSensitive = "CASE_SENSITIVE"
)

var (
	matchOptions = setOf(matchEquals, matchAbsent, "STARTS_WITH", "ENDS_WITH", "CONTAINS",
		"GREATER_THAN_OR_EQUAL", matchCaseSensitive, "CASE_INSENSITIVE")
	identityAttributes = setOf("organization", "division", "department", "costCenter")
	productAttributes  = setOf("feature", "inferenceType", "model", "provider")
	dimensionKeys      = setOf("AZ", "INSTANCE_TYPE", "LINKED_ACCOUNT", "LINKED_ACCOUNT_NAME", "OPERATION",
		"PURCHASE_TYPE", "REGION", spendAttributionIdentityCenterUser, "IDENTITY_CENTER_GROUP",
		spendAttributionIAMPrincipal, "SERVICE", "SERVICE_CODE", "USAGE_TYPE", "USAGE_TYPE_GROUP",
		"RECORD_TYPE", "OPERATING_SYSTEM", "TENANCY", "SCOPE", "PLATFORM", "SUBSCRIPTION_ID",
		"LEGAL_ENTITY_NAME", "INVOICING_ENTITY", "DEPLOYMENT_OPTION", "DATABASE_ENGINE",
		"CACHE_ENGINE", "INSTANCE_TYPE_FAMILY", "BILLING_ENTITY", "RESERVATION_ID", "RESOURCE_ID",
		"RIGHTSIZING_TYPE", "SAVINGS_PLANS_TYPE", "SAVINGS_PLAN_ARN", "PAYMENT_OPTION",
		"RESERVATION_MODIFIED", "TAG_KEY", "COST_CATEGORY_NAME")
)

// validateExpression checks a budget filter expression and everything nested
// in it.
func validateExpression(e *Expression) *Error {
	if err := validateLeafFilters(e); err != nil {
		return err
	}

	for _, list := range [][]Expression{e.And, e.Or} {
		for i := range list {
			if err := validateExpression(&list[i]); err != nil {
				return err
			}
		}
	}

	if e.Not != nil {
		return validateExpression(e.Not)
	}

	return nil
}

// validateLeafFilters checks the filters that e applies itself.
func validateLeafFilters(e *Expression) *Error {
	if d := e.Dimensions; d != nil {
		if err := validateDimensionFilter(d); err != nil {
			return err
		}
	}

	if v := e.Tags; v != nil {
		if err := validateKeyFilter("Tags", v.Values, v.MatchOptions); err != nil {
			return err
		}
	}

	if v := e.CostCategories; v != nil {
		if err := validateKeyFilter("CostCategories", v.Values, v.MatchOptions); err != nil {
			return err
		}
	}

	if v := e.IdentityCenterAttributes; v != nil {
		if err := validateIdentityFilter(v); err != nil {
			return err
		}
	}

	if v := e.ProductAttributes; v != nil {
		return validateProductFilter(v)
	}

	return nil
}

func validateDimensionFilter(d *ExpressionDimensionValues) *Error {
	if err := checkEnum("Dimensions Key", d.Key, dimensionKeys); err != nil {
		return err
	}

	if len(d.Values) == 0 {
		return invalidParameter("Dimensions Values must contain at least one entry")
	}

	return validateKeyFilter("Dimensions", d.Values, d.MatchOptions)
}

// validateKeyFilter checks the values and match options of a filter; values
// may be omitted but not empty.
func validateKeyFilter(name string, values, options []string) *Error {
	if values != nil && len(values) == 0 {
		return invalidParameter("%s Values must contain at least one entry", name)
	}

	for _, v := range values {
		if utf8.RuneCountInString(v) > maxFilterValueLength {
			return invalidParameter("%s Values entries must be at most %d characters", name, maxFilterValueLength)
		}
	}

	return checkEnums(name+" MatchOptions", options, matchOptions)
}

func validateIdentityFilter(v *IdentityCenterAttributeValues) *Error {
	if err := checkEnum("IdentityCenterAttributes Key", v.Key, identityAttributes); err != nil {
		return err
	}

	if len(v.Values) > maxIdentityFilterValues {
		return invalidParameter("IdentityCenterAttributes Values must contain at most %d entries", maxIdentityFilterValues)
	}

	invalid := func(s string) bool { return s == "" || strings.ContainsFunc(s, unicode.IsControl) }
	if slices.ContainsFunc(v.Values, invalid) {
		return invalidParameter("IdentityCenterAttributes Values must be non-empty and free of control characters")
	}

	return validateKeyFilter("IdentityCenterAttributes", v.Values, v.MatchOptions)
}

// validateProductFilter checks a product attribute filter: it matches either
// EQUALS, optionally CASE_SENSITIVE, or ABSENT without values.
func validateProductFilter(v *ProductAttributeValues) *Error {
	if err := checkEnum("ProductAttributes Key", v.Key, productAttributes); err != nil {
		return err
	}

	absent := slices.Contains(v.MatchOptions, matchAbsent)
	equals := slices.Contains(v.MatchOptions, matchEquals)

	if len(v.MatchOptions) > 0 && absent == equals {
		return invalidParameter("ProductAttributes MatchOptions must specify either %s or %s", matchEquals, matchAbsent)
	}

	if absent && slices.Contains(v.MatchOptions, matchCaseSensitive) {
		return invalidParameter("%s cannot be combined with %s", matchCaseSensitive, matchAbsent)
	}

	if absent != (len(v.Values) == 0) {
		return invalidParameter("ProductAttributes Values is required unless MatchOptions is %s", matchAbsent)
	}

	return validateKeyFilter("ProductAttributes", v.Values, v.MatchOptions)
}
