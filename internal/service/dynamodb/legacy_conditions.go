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

// legacyOperatorOf returns the ComparisonOperator called name.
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
	case name == keywordBetween && compareAttributeValues(values[0], values[1], ">"):
		return invalidParameter("The BETWEEN condition was provided a range where the lower bound is greater than the upper bound")
	default:
		return nil
	}
}

// legacyJoiner returns the keyword that joins the conditions of a request as
// its ConditionalOperator says.
func legacyJoiner(operator string, conditions int) (string, error) {
	switch {
	case operator == "":
		return keywordAnd, nil
	case conditions == 0:
		return "", expressionError("ConditionalOperator cannot be used without Filter or Expected")
	case conditions < 2:
		return "", expressionError("ConditionalOperator can only be used when Filter or Expected has two or more elements")
	case operator != keywordAnd && operator != keywordOr:
		return "", expressionError(fmt.Sprintf("Value '%s' at 'conditionalOperator' failed to satisfy constraint: "+
			"Member must satisfy enum value set: [%s, %s]", operator, keywordAnd, keywordOr))
	default:
		return operator, nil
	}
}

// expectedConditions converts Expected to the conditions it stands for,
// refusing an entry whose fields do not go together.
func expectedConditions(expected map[string]ExpectedAttributeValue) (map[string]KeyCondition, error) {
	conditions := make(map[string]KeyCondition, len(expected))

	for _, name := range slices.Sorted(maps.Keys(expected)) {
		entry := expected[name]

		condition, err := expectedCondition(name, &entry)
		if err != nil {
			return nil, err
		}

		err = validateLegacyCondition("expected."+name, condition.ComparisonOperator, condition.AttributeValueList)
		if err != nil {
			return nil, err
		}

		conditions[name] = condition
	}

	return conditions, nil
}

func expectedCondition(name string, entry *ExpectedAttributeValue) (KeyCondition, error) {
	refuse := func(fault string) (KeyCondition, error) {
		return KeyCondition{}, invalidParameter("%s for Attribute: %s", fault, name)
	}
	operator, values := entry.ComparisonOperator, entry.AttributeValueList

	switch {
	case entry.Exists != nil && operator != "":
		return refuse("Exists and ComparisonOperator cannot be used together")
	case entry.Value != nil && values != nil:
		return refuse("Value and AttributeValueList cannot be used together")
	case values != nil && operator == "":
		return refuse("AttributeValueList can only be used with a ComparisonOperator")
	}

	if entry.Value != nil {
		values = []AttributeValue{*entry.Value}
	}

	if operator == "" {
		return existenceCondition(name, entry)
	}

	if known, ok := legacyOperatorOf(operator); ok && known.values != 0 && values == nil {
		return refuse("Value or AttributeValueList must be used with ComparisonOperator: " + operator)
	}

	return KeyCondition{ComparisonOperator: operator, AttributeValueList: values}, nil
}

// existenceCondition converts an entry in the Value and Exists form.
func existenceCondition(name string, entry *ExpectedAttributeValue) (KeyCondition, error) {
	refuse := func(fault string) (KeyCondition, error) {
		return KeyCondition{}, invalidParameter("%s for Attribute: %s", fault, name)
	}

	switch mustExist := entry.Exists == nil || *entry.Exists; {
	case !mustExist && entry.Value != nil:
		return refuse("Value cannot be used when Exists is false")
	case !mustExist:
		return KeyCondition{ComparisonOperator: typeNull}, nil
	case entry.Value != nil:
		return KeyCondition{ComparisonOperator: "EQ", AttributeValueList: []AttributeValue{*entry.Value}}, nil
	case entry.Exists == nil:
		return refuse("Value must be provided when Exists is null")
	default:
		return refuse("Value must be provided when Exists is true")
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
