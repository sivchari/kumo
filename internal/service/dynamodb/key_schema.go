package dynamodb

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// checkKeyDefinitions refuses a CreateTable request whose key schemas and
// AttributeDefinitions do not describe the same attributes: every key attribute
// of the table and of its indexes is defined, and every definition is a key of
// one of them.
func checkKeyDefinitions(req *CreateTableRequest) error {
	if err := checkTableKeySchema(req.KeySchema); err != nil {
		return err
	}

	defined, err := definedKeyTypes(req.AttributeDefinitions)
	if err != nil {
		return err
	}

	schemas := [][]KeySchemaElement{req.KeySchema}
	for i := range req.GlobalSecondaryIndexes {
		schemas = append(schemas, req.GlobalSecondaryIndexes[i].KeySchema)
	}

	for i := range req.LocalSecondaryIndexes {
		schemas = append(schemas, req.LocalSecondaryIndexes[i].KeySchema)
	}

	used := make(map[string]bool, len(defined))

	for _, schema := range schemas {
		for _, key := range schema {
			if _, ok := defined[key.AttributeName]; !ok {
				return newValidationException(invalidParametersPrefix +
					"Some index key attributes are not defined in AttributeDefinitions: " + key.AttributeName)
			}

			used[key.AttributeName] = true
		}
	}

	if len(used) == len(defined) {
		return nil
	}

	if len(schemas) == 1 {
		return newValidationException(invalidParametersPrefix +
			"Number of attributes in KeySchema does not exactly match number of attributes defined in AttributeDefinitions")
	}

	return newValidationException(fmt.Sprintf(invalidParametersPrefix+
		"Some AttributeDefinitions are not used. AttributeDefinitions: [%s], keys used: [%s]",
		strings.Join(slices.Sorted(maps.Keys(defined)), ", "),
		strings.Join(slices.Sorted(maps.Keys(used)), ", ")))
}

// checkTableKeySchema refuses a primary key that is not one HASH element,
// optionally followed by one RANGE element of another attribute.
func checkTableKeySchema(schema []KeySchemaElement) error {
	switch {
	case len(schema) == 0:
		return newValidationException("KeySchema is required")
	case len(schema) > 2:
		return newValidationException(validationErrorPrefix +
			"Value at 'keySchema' failed to satisfy constraint: Member must have length less than or equal to 2")
	case schema[0].KeyType != keyTypeHash:
		return newValidationException("Invalid KeySchema: The first KeySchemaElement is not a HASH key type")
	case len(schema) == 1:
		return nil
	case schema[1].KeyType != keyTypeRange:
		return newValidationException("Invalid KeySchema: The second KeySchemaElement is not a RANGE key type")
	case schema[0].AttributeName == schema[1].AttributeName:
		return newValidationException("Both the Hash Key and the Range Key element in the KeySchema have the same name")
	default:
		return nil
	}
}

// definedKeyTypes returns the type of each defined attribute, refusing a name
// defined twice and a type that no key can have.
func definedKeyTypes(definitions []AttributeDefinition) (map[string]string, error) {
	types := make(map[string]string, len(definitions))

	for _, definition := range definitions {
		name := definition.AttributeName
		if _, ok := types[name]; ok {
			return nil, newValidationException("Attribute Name is duplicated: " + name)
		}

		switch definition.AttributeType {
		case "S", "N", "B":
		default:
			return nil, newValidationException(fmt.Sprintf(validationErrorPrefix+
				"Value '%s' at 'attributeDefinitions.attributeType' failed to satisfy constraint: "+
				"Member must satisfy enum value set: [B, N, S]", definition.AttributeType))
		}

		types[name] = definition.AttributeType
	}

	return types, nil
}
