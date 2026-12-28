package dynamodb

import (
	"net/http"
	"slices"
	"strings"
)

// The kinds of placeholder, as the refusals name them.
const (
	attributeNames  = "ExpressionAttributeNames"
	attributeValues = "ExpressionAttributeValues"
)

// expressionUse is the expressions of one operation beside the names and values
// that they may use.
type expressionUse struct {
	// conditions holds the key condition, filter and condition expressions.
	conditions []string
	update     string
	projection string
	names      map[string]string
	values     map[string]AttributeValue
}

// fault returns the refusal of names and values that the expressions cannot
// use, or "". It leaves a request with a faulty expression to the refusal of
// that expression.
func (u expressionUse) fault() string {
	valued := u.update != "" || slices.ContainsFunc(u.conditions, func(c string) bool { return c != "" })

	switch {
	case len(u.names) == 0 && len(u.values) == 0:
		return ""
	case len(u.names) > 0 && !valued && u.projection == "":
		return attributeNames + " can only be specified when using expressions"
	case len(u.values) > 0 && !valued:
		return attributeValues + " can only be specified when using expressions"
	}

	expressions := append([]string{u.update, u.projection}, u.conditions...)
	names := unusedPlaceholders(u.names, expressions)
	values := unusedPlaceholders(u.values, expressions)

	// The expressions are parsed again only when something looks unused.
	switch {
	case names == "" && values == "", !u.parses():
		return ""
	case names != "":
		return "Value provided in " + attributeNames + " unused in expressions: keys: {" + names + "}"
	default:
		return "Value provided in " + attributeValues + " unused in expressions: keys: {" + values + "}"
	}
}

// parses reports whether every expression parses and defines what it uses.
func (u expressionUse) parses() bool {
	if u.update != "" && checkUpdateExpression(u.update, u.names, u.values, nil) != nil {
		return false
	}

	for _, condition := range u.conditions {
		if _, err := evaluateCondition(nil, newConditionInput(condition, u.names, u.values, "")); err != nil {
			return false
		}
	}

	_, err := parseProjectionExpression(u.projection, u.names)

	return err == nil
}

// unusedPlaceholders lists the keys of placeholders that no expression holds.
func unusedPlaceholders[V any](placeholders map[string]V, expressions []string) string {
	var unused []string

	for placeholder := range placeholders {
		if !slices.ContainsFunc(expressions, func(e string) bool { return holdsPlaceholder(e, placeholder) }) {
			unused = append(unused, placeholder)
		}
	}

	slices.Sort(unused)

	return strings.Join(unused, ", ")
}

// holdsPlaceholder reports whether expression has placeholder as a whole, not
// only as the start of a longer one.
func holdsPlaceholder(expression, placeholder string) bool {
	// The empty string is in every place, so the search would not advance.
	if placeholder == "" {
		return false
	}

	for _, rest, found := strings.Cut(expression, placeholder); found; _, rest, found = strings.Cut(rest, placeholder) {
		if rest == "" || !isPlaceholderByte(rest[0]) {
			return true
		}
	}

	return false
}

func isPlaceholderByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// acceptPlaceholders writes the refusal of names and values that cannot be used,
// reporting whether there was none. envelope starts the message.
func acceptPlaceholders(w http.ResponseWriter, envelope string, use expressionUse) bool {
	fault := use.fault()
	if fault == "" {
		return true
	}

	writeDynamoDBError(w, errCodeValidation, envelope+fault, http.StatusBadRequest)

	return false
}

func (r *PutItemRequest) expressionUse() expressionUse {
	return expressionUse{
		conditions: []string{r.ConditionExpression},
		names:      r.ExpressionAttributeNames, values: r.ExpressionAttributeValues,
	}
}

func (r *DeleteItemRequest) expressionUse() expressionUse {
	return expressionUse{
		conditions: []string{r.ConditionExpression},
		names:      r.ExpressionAttributeNames, values: r.ExpressionAttributeValues,
	}
}

func (r *UpdateItemRequest) expressionUse() expressionUse {
	return expressionUse{
		conditions: []string{r.ConditionExpression}, update: r.UpdateExpression,
		names: r.ExpressionAttributeNames, values: r.ExpressionAttributeValues,
	}
}

// readUse is the use of an operation that reads items by their keys, which
// takes no values.
func readUse(projection string, names map[string]string) expressionUse {
	return expressionUse{projection: projection, names: names}
}

func (r *QueryRequest) expressionUse() expressionUse {
	return expressionUse{
		conditions: []string{r.KeyConditionExpression, r.FilterExpression}, projection: r.ProjectionExpression,
		names: r.ExpressionAttributeNames, values: r.ExpressionAttributeValues,
	}
}

func (r *ScanRequest) expressionUse() expressionUse {
	return expressionUse{
		conditions: []string{r.FilterExpression}, projection: r.ProjectionExpression,
		names: r.ExpressionAttributeNames, values: r.ExpressionAttributeValues,
	}
}

// expressionUse returns nothing to check for a Put or Delete without a
// condition: DynamoDB does not read their values.
func (w TransactWriteItem) expressionUse() expressionUse {
	var use expressionUse

	switch {
	case w.Put != nil && w.Put.ConditionExpression != "":
		use = expressionUse{
			conditions: []string{w.Put.ConditionExpression},
			names:      w.Put.ExpressionAttributeNames, values: w.Put.ExpressionAttributeValues,
		}
	case w.Delete != nil && w.Delete.ConditionExpression != "":
		use = expressionUse{
			conditions: []string{w.Delete.ConditionExpression},
			names:      w.Delete.ExpressionAttributeNames, values: w.Delete.ExpressionAttributeValues,
		}
	case w.Update != nil:
		use = expressionUse{
			conditions: []string{w.Update.ConditionExpression}, update: w.Update.UpdateExpression,
			names: w.Update.ExpressionAttributeNames, values: w.Update.ExpressionAttributeValues,
		}
	case w.ConditionCheck != nil:
		use = expressionUse{
			conditions: []string{w.ConditionCheck.ConditionExpression},
			names:      w.ConditionCheck.ExpressionAttributeNames, values: w.ConditionCheck.ExpressionAttributeValues,
		}
	}

	return use
}
