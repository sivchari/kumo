package dynamodb

import (
	"fmt"
	"slices"
)

const errCodeLimitExceeded = "LimitExceededException"

// updatedCapacityAndIndexes returns a copy of table with the billing mode and
// the global secondary index changes of req, or the refusal of the first that
// cannot be made. table is not modified.
func updatedCapacityAndIndexes(table *Table, req *UpdateTableRequest) (*Table, error) {
	next := cloneTable(table)
	// Ahead of the indexes: a new one is checked against the new billing mode.
	if err := switchBillingMode(next, req.BillingMode, req.ProvisionedThroughput); err != nil {
		return nil, err
	}

	if len(req.GlobalSecondaryIndexUpdates) == 0 {
		return next, nil
	}

	if err := updateIndexes(next, req.AttributeDefinitions, req.GlobalSecondaryIndexUpdates); err != nil {
		return nil, err
	}

	return next, nil
}

// switchBillingMode puts table in mode, and leaves it alone when mode is empty.
// An on-demand table keeps no throughput; throughput is what a table switched
// to provisioned capacity gets.
func switchBillingMode(table *Table, mode string, throughput *ProvisionedThroughput) error {
	switch mode {
	case "":
		return nil
	case billingModePayPerRequest:
		table.ProvisionedThroughput = nil

		for i := range table.GlobalSecondaryIndexes {
			table.GlobalSecondaryIndexes[i].ProvisionedThroughput = nil
		}
	case billingModeProvisioned:
		if throughput != nil {
			table.ProvisionedThroughput = clonePtr(throughput)
		}
	default:
		return newValidationException(fmt.Sprintf(validationErrorPrefix+
			"Value '%s' at 'billingMode' failed to satisfy constraint: "+
			"Member must satisfy enum value set: [PROVISIONED, PAY_PER_REQUEST]", mode))
	}

	table.BillingMode = mode

	return nil
}

// updateIndexes makes updates to the global secondary indexes of table. Only
// one index can be created or deleted at a time. Afterwards table defines the
// attributes that its keys use and no others.
func updateIndexes(table *Table, definitions []AttributeDefinition, updates []GlobalSecondaryIndexUpdate) error {
	changed := 0

	for i := range updates {
		if updates[i].Create != nil || updates[i].Delete != nil {
			changed++
		}
	}

	if changed > 1 {
		return &TableError{
			Code: errCodeLimitExceeded,
			Message: "Subscriber limit exceeded: " +
				"Only 1 online index can be created or deleted simultaneously per table",
		}
	}

	if err := addAttributeDefinitions(table, definitions); err != nil {
		return err
	}

	for i := range updates {
		if err := updateOneIndex(table, definitions, &updates[i]); err != nil {
			return err
		}
	}

	dropUnusedDefinitions(table)

	return nil
}

// addAttributeDefinitions adds the definitions that table does not have. An
// attribute that is already defined keeps its type, whatever the request says.
func addAttributeDefinitions(table *Table, definitions []AttributeDefinition) error {
	defined := keyAttributeTypes(table)
	declared := make(map[string]bool, len(definitions))

	for _, definition := range definitions {
		name := definition.AttributeName
		if declared[name] {
			return newValidationException("Attribute Name is duplicated: " + name)
		}

		declared[name] = true

		if _, ok := defined[name]; !ok {
			table.AttributeDefinitions = append(table.AttributeDefinitions, definition)
		}
	}

	return nil
}

// dropUnusedDefinitions removes the definitions of the attributes that neither
// the table nor any index uses as a key.
func dropUnusedDefinitions(table *Table) {
	used := keyNames(table.KeySchema)
	for _, index := range secondaryIndexes(table) {
		used = append(used, keyNames(index.keySchema)...)
	}

	table.AttributeDefinitions = slices.DeleteFunc(table.AttributeDefinitions, func(d AttributeDefinition) bool {
		return !slices.Contains(used, d.AttributeName)
	})
}

// updateOneIndex makes the one change of update to table. declared is what the
// request defines, which a new index takes its key attributes from.
func updateOneIndex(table *Table, declared []AttributeDefinition, update *GlobalSecondaryIndexUpdate) error {
	switch {
	case update.Create != nil && update.Update == nil && update.Delete == nil:
		return createIndex(table, declared, update.Create)
	case update.Update != nil && update.Create == nil && update.Delete == nil:
		at, err := findGlobalIndex(table, update.Update.IndexName)
		if err == nil && update.Update.ProvisionedThroughput != nil {
			table.GlobalSecondaryIndexes[at].ProvisionedThroughput = update.Update.ProvisionedThroughput
		}

		return err
	case update.Delete != nil && update.Create == nil && update.Update == nil:
		at, err := findGlobalIndex(table, update.Delete.IndexName)
		if err == nil {
			table.GlobalSecondaryIndexes = slices.Delete(table.GlobalSecondaryIndexes, at, at+1)
		}

		return err
	default:
		return newValidationException(invalidParametersPrefix +
			"A GlobalSecondaryIndexUpdate must have exactly one of Create, Update and Delete")
	}
}

// createIndex adds index to table. Its name has to be new, and the request has
// to declare each of its key attributes, the table's own included.
func createIndex(table *Table, declared []AttributeDefinition, index *GlobalSecondaryIndex) error {
	if slices.ContainsFunc(secondaryIndexes(table), func(i secondaryIndex) bool { return i.name == index.IndexName }) {
		return newValidationException(invalidParametersPrefix + "Duplicate index name: " + index.IndexName)
	}

	if len(index.KeySchema) == 0 || index.KeySchema[0].KeyType != keyTypeHash {
		return newValidationException("Invalid KeySchema: The first KeySchemaElement is not a HASH key type")
	}

	for _, key := range index.KeySchema {
		if !slices.ContainsFunc(declared, func(d AttributeDefinition) bool { return d.AttributeName == key.AttributeName }) {
			return newValidationException(invalidParametersPrefix +
				"Some index key attributes are not defined in AttributeDefinitions: " + key.AttributeName)
		}
	}

	if err := validateIndexProjection(index.Projection); err != nil {
		return err
	}

	if err := validateIndexThroughput(sourceBillingMode(table), index); err != nil {
		return err
	}

	table.GlobalSecondaryIndexes = append(table.GlobalSecondaryIndexes, *index)

	return nil
}

// validateIndexProjection checks that a projection names attributes exactly
// when its type takes them.
func validateIndexProjection(projection Projection) error {
	switch {
	case projection.ProjectionType == "INCLUDE" && len(projection.NonKeyAttributes) == 0:
		return newValidationException(invalidParametersPrefix +
			"ProjectionType is INCLUDE, but NonKeyAttributes is not specified")
	case projection.ProjectionType == projectionTypeKeysOnly && projection.NonKeyAttributes != nil:
		return newValidationException(invalidParametersPrefix +
			"ProjectionType is KEYS_ONLY, but NonKeyAttributes is specified")
	default:
		return nil
	}
}

// validateIndexThroughput checks that a new index states a throughput exactly
// when the billing mode of its table is provisioned.
func validateIndexThroughput(billingMode string, index *GlobalSecondaryIndex) error {
	given := index.ProvisionedThroughput
	onDemand := billingMode == billingModePayPerRequest

	switch {
	case onDemand && given != nil:
		return newValidationException(fmt.Sprintf(invalidParametersPrefix+
			"Neither ReadCapacityUnits nor WriteCapacityUnits can be specified for index: %s "+
			"when BillingMode is PAY_PER_REQUEST", index.IndexName))
	case !onDemand && given == nil:
		return newValidationException(fmt.Sprintf(invalidParametersPrefix+
			"Both ReadCapacityUnits and WriteCapacityUnits must be specified for index: %s", index.IndexName))
	case !onDemand && (given.ReadCapacityUnits < 1 || given.WriteCapacityUnits < 1):
		return validateThroughput(given)
	default:
		return nil
	}
}

// findGlobalIndex returns where the global index with the given name is.
func findGlobalIndex(table *Table, name string) (int, error) {
	at := slices.IndexFunc(table.GlobalSecondaryIndexes, func(i GlobalSecondaryIndex) bool { return i.IndexName == name })
	if at < 0 {
		return at, &TableError{
			Code:    errCodeResourceNotFound,
			Message: fmt.Sprintf("Requested resource not found: Index %s for table %s", name, table.Name),
		}
	}

	return at, nil
}
