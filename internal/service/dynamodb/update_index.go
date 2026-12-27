package dynamodb

import (
	"slices"
)

const errCodeLimitExceeded = "LimitExceededException"

// updateIndexes returns a copy of table with updates made to its global
// secondary indexes, or the refusal of the first that cannot be made. Only one
// index can be created or deleted at a time. table is not modified.
func updateIndexes(
	table *Table, definitions []AttributeDefinition, updates []GlobalSecondaryIndexUpdate,
) (*Table, error) {
	changed := 0

	for i := range updates {
		if updates[i].Create != nil || updates[i].Delete != nil {
			changed++
		}
	}

	if changed > 1 {
		return nil, &TableError{
			Code:    errCodeLimitExceeded,
			Message: "Subscriber limit exceeded: Only 1 online index can be created or deleted simultaneously",
		}
	}

	next := cloneTable(table)
	if err := addAttributeDefinitions(next, definitions); err != nil {
		return nil, err
	}

	for i := range updates {
		if err := updateOneIndex(next, &updates[i]); err != nil {
			return nil, err
		}
	}

	return next, nil
}

// addAttributeDefinitions adds the definitions that table does not have. The
// type of a defined attribute cannot change.
func addAttributeDefinitions(table *Table, definitions []AttributeDefinition) error {
	types := keyAttributeTypes(table)

	for _, definition := range definitions {
		switch defined, ok := types[definition.AttributeName]; {
		case !ok:
			table.AttributeDefinitions = append(table.AttributeDefinitions, definition)
		case defined != definition.AttributeType:
			return newValidationException(invalidParametersPrefix +
				"AttributeDefinitions cannot change the type of attribute " + definition.AttributeName)
		}
	}

	return nil
}

// updateOneIndex makes the one change of update to table.
func updateOneIndex(table *Table, update *GlobalSecondaryIndexUpdate) error {
	switch {
	case update.Create != nil && update.Update == nil && update.Delete == nil:
		return createIndex(table, update.Create)
	case update.Update != nil && update.Create == nil && update.Delete == nil:
		at, err := findGlobalIndex(table, update.Update.IndexName)
		if err == nil && update.Update.ProvisionedThroughput != nil {
			table.GlobalSecondaryIndexes[at].ProvisionedThroughput = update.Update.ProvisionedThroughput
		}

		return err
	case update.Delete != nil && update.Create == nil && update.Update == nil:
		return deleteIndex(table, update.Delete.IndexName)
	default:
		return newValidationException(invalidParametersPrefix +
			"A GlobalSecondaryIndexUpdate must have exactly one of Create, Update and Delete")
	}
}

// createIndex adds index to table. Its name has to be new, and its key
// attributes defined.
func createIndex(table *Table, index *GlobalSecondaryIndex) error {
	if slices.ContainsFunc(secondaryIndexes(table), func(i secondaryIndex) bool { return i.name == index.IndexName }) {
		return newValidationException(invalidParametersPrefix + "Duplicate index name: " + index.IndexName)
	}

	if keyAttrName(index.KeySchema, keyTypeHash) == "" {
		return newValidationException(invalidParametersPrefix + "No hash key in the key schema of " + index.IndexName)
	}

	types := keyAttributeTypes(table)
	for _, key := range index.KeySchema {
		if _, ok := types[key.AttributeName]; !ok {
			return newValidationException(invalidParametersPrefix +
				"Some index key attributes are not defined in AttributeDefinitions: " + key.AttributeName)
		}
	}

	table.GlobalSecondaryIndexes = append(table.GlobalSecondaryIndexes, *index)

	return nil
}

// findGlobalIndex returns where the global index with the given name is.
func findGlobalIndex(table *Table, name string) (int, error) {
	at := slices.IndexFunc(table.GlobalSecondaryIndexes, func(i GlobalSecondaryIndex) bool { return i.IndexName == name })
	if at < 0 {
		return at, &TableError{
			Code:    errCodeResourceNotFound,
			Message: "Requested resource not found: Index: " + name + " not found",
		}
	}

	return at, nil
}

// deleteIndex removes the global index with the given name, and the definitions
// of the attributes that only it used as keys.
func deleteIndex(table *Table, name string) error {
	at, err := findGlobalIndex(table, name)
	if err != nil {
		return err
	}

	removed := keyNames(table.GlobalSecondaryIndexes[at].KeySchema)
	table.GlobalSecondaryIndexes = slices.Delete(table.GlobalSecondaryIndexes, at, at+1)

	used := keyNames(table.KeySchema)
	for _, index := range secondaryIndexes(table) {
		used = append(used, keyNames(index.keySchema)...)
	}

	table.AttributeDefinitions = slices.DeleteFunc(table.AttributeDefinitions, func(d AttributeDefinition) bool {
		return slices.Contains(removed, d.AttributeName) && !slices.Contains(used, d.AttributeName)
	})

	return nil
}
