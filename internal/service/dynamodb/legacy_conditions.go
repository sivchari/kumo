package dynamodb

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// oneOrMore is the value count of an operator that takes a list.
const oneOrMore = -1

// legacyOperatorNames lists the ComparisonOperator values as DynamoDB quotes
// them.
const legacyOperatorNames = "[IN, NULL, BETWEEN, LT, NOT_CONTAINS, EQ, GT, NOT_NULL, NE, LE, BEGINS_WITH, GE, CONTAINS]"

// legacyOperator describes a ComparisonOperator of the legacy conditions.
type legacyOperator struct {
	values int      // how many values it takes, or oneOrMore
	types  []string // the types its values may have
	// format writes the condition from the attribute's placeholder followed by
	// those of the values.
	format string
}

// legacyOperator returns the ComparisonOperator called name.
func legacyOperatorOf(name string) (legacyOperator, bool) {
	scalar := []string{"S", "N", "B"}
	contained := []string{"S", "N", "B", typeBool, typeNull}
	operators := map[string]legacyOperator{
		"EQ":           {1, attributeTypeDescriptors, "%s = %s"},
		"NE":           {1, attributeTypeDescriptors, "%s <> %s"},
		"LE":           {1, scalar, "%s <= %s"},
		"LT":           {1, scalar, "%s < %s"},
		"GE":           {1, scalar, "%s >= %s"},
		"GT":           {1, scalar, "%s > %s"},
		keywordBetween: {2, scalar, "%s BETWEEN %s AND %s"},
		"IN":           {oneOrMore, scalar, "%s IN (%s)"},
		"BEGINS_WITH":  {1, []string{"S", "B"}, "begins_with(%s, %s)"},
		"CONTAINS":     {1, contained, "contains(%s, %s)"},
		// Unlike NOT contains(), it does not hold of a missing attribute.
		"NOT_CONTAINS": {1, contained, "(attribute_exists(%[1]s) AND NOT contains(%[1]s, %[2]s))"},
		typeNull:       {0, nil, "attribute_not_exists(%s)"},
		"NOT_NULL":     {0, nil, "attribute_exists(%s)"},
	}

	operator, known := operators[name]

	return operator, known
}

// validateLegacyCondition checks the operator of a condition against its
// values. member names the condition in the request.
func validateLegacyCondition(member, name string, values []AttributeValue) error {
	operator, known := legacyOperatorOf(name)
	if !known {
		return expressionError(fmt.Sprintf(
			"Value '%s' at '%s.member.comparisonOperator' failed to satisfy constraint: "+
				"Member must satisfy enum value set: %s", name, member, legacyOperatorNames))
	}

	if (operator.values == oneOrMore && len(values) == 0) ||
		(operator.values != oneOrMore && len(values) != operator.values) {
		return invalidParameter("Invalid number of argument(s) for the %s ComparisonOperator", name)
	}

	return validateLegacyValues(name, operator, values)
}

func validateLegacyValues(name string, operator legacyOperator, values []AttributeValue) error {
	types := make([]string, len(values))

	for i := range values {
		types[i] = attributeTypeDescriptor(&values[i])
		if types[i] == "" {
			return expressionError("Supplied AttributeValue is empty, must contain exactly one of the supported datatypes")
		}
	}

	switch {
	case len(values) == 0:
		return nil
	case !slices.Contains(operator.types, types[0]):
		return invalidParameter("ComparisonOperator %s is not valid for %s AttributeValue type", name, types[0])
	case len(slices.Compact(types)) > 1:
		return invalidParameter("AttributeValues inside AttributeValueList must be of same type")
	case name == "BETWEEN" && compareAttributeValues(values[0], values[1], ">"):
		return invalidParameter("The BETWEEN condition was provided a range where the lower bound is greater than the upper bound")
	default:
		return nil
	}
}

func invalidParameter(format string, args ...any) error {
	return expressionError(invalidParametersPrefix + fmt.Sprintf(format, args...))
}

// legacyExpression writes validated conditions, in the order of their names,
// joined by joiner, adding placeholders starting with prefix to names and
// values. An attribute name is never written into the expression, where a
// reserved word or a character such as "." would be read as syntax.
func legacyExpression(
	conditions map[string]KeyCondition, joiner, prefix string, names map[string]string, values map[string]AttributeValue,
) string {
	clauses := make([]string, 0, len(conditions))

	for _, name := range slices.Sorted(maps.Keys(conditions)) {
		condition := conditions[name]
		operator, _ := legacyOperatorOf(condition.ComparisonOperator)
		args := []any{addPlaceholder(names, "#"+prefix, name)}

		placeholders := make([]string, 0, len(condition.AttributeValueList))
		for i := range condition.AttributeValueList {
			placeholders = append(placeholders, addPlaceholder(values, ":"+prefix, condition.AttributeValueList[i]))
		}

		if operator.values == oneOrMore {
			args = append(args, strings.Join(placeholders, ", "))
		} else {
			for _, placeholder := range placeholders {
				args = append(args, placeholder)
			}
		}

		clauses = append(clauses, fmt.Sprintf(operator.format, args...))
	}

	return strings.Join(clauses, " "+joiner+" ")
}
