package cognito

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// The limits that Cognito puts on custom attributes.
const (
	maxCustomAttributes     = 50
	maxAttributesPerRequest = 25
	maxAttributeNameLength  = 20

	customPrefix    = "custom:"
	developerPrefix = "dev:"
)

// AddCustomAttributes handles the AddCustomAttributes API.
func (s *Service) AddCustomAttributes(w http.ResponseWriter, r *http.Request) {
	var req AddCustomAttributesRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.AddCustomAttributes(r.Context(), req.UserPoolID, req.CustomAttributes))
}

// AddCustomAttributes adds custom attributes, named without their prefix, to
// the schema of a pool, from which they cannot be removed.
func (s *MemoryStorage) AddCustomAttributes(_ context.Context, userPoolID string, attributes []SchemaAttributeOutput) error {
	added, err := customAttributes(attributes)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	stored, ok := s.UserPools[userPoolID]
	if !ok {
		return &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	// A response may still be being made from the stored pool.
	pool := *stored
	pool.Schema = slices.Clone(stored.Schema)

	for _, attribute := range added {
		named := func(a SchemaAttributeOutput) bool { return a.Name == attribute.Name }
		if slices.ContainsFunc(pool.Schema, named) {
			return invalidParameter("Attribute " + attribute.Name + " already exists in the schema")
		}

		pool.Schema = append(pool.Schema, attribute)
	}

	if countCustom(pool.Schema) > maxCustomAttributes {
		return invalidParameter(fmt.Sprintf("A user pool can have up to %d custom attributes", maxCustomAttributes))
	}

	pool.LastModifiedDate = time.Now()
	s.UserPools[userPoolID] = &pool

	s.saveLocked()

	return nil
}

// customAttributes returns the attributes that a request adds, named as the
// schema of a pool names them.
func customAttributes(requested []SchemaAttributeOutput) ([]SchemaAttributeOutput, error) {
	if len(requested) == 0 || len(requested) > maxAttributesPerRequest {
		return nil, invalidParameter(fmt.Sprintf("CustomAttributes must have 1 to %d members", maxAttributesPerRequest))
	}

	added := slices.Clone(requested)

	for i := range added {
		attribute := &added[i]

		if length := utf8.RuneCountInString(attribute.Name); length == 0 || length > maxAttributeNameLength {
			return nil, invalidParameter(fmt.Sprintf("Attribute names must have 1 to %d characters", maxAttributeNameLength))
		}

		if attribute.Required {
			return nil, invalidParameter(msgRequiredCustomAttribute)
		}

		attribute.AttributeDataType = cmp.Or(attribute.AttributeDataType, attributeDataTypeString)

		attribute.Name = customPrefix + attribute.Name
		if attribute.DeveloperOnlyAttribute {
			attribute.Name = developerPrefix + attribute.Name
		}
	}

	return added, nil
}

// countCustom returns how many attributes of a schema are custom ones.
func countCustom(schema []SchemaAttributeOutput) int {
	count := 0

	for i := range schema {
		if strings.HasPrefix(strings.TrimPrefix(schema[i].Name, developerPrefix), customPrefix) {
			count++
		}
	}

	return count
}
