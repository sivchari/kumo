package dynamodb

import (
	"cmp"
	"fmt"
	"slices"
)

const errCodeLimitExceeded = "LimitExceededException"

// DynamoDB's quotas for the indexes of one table. An account can raise only
// the global one.
const (
	maxGlobalSecondaryIndexes = 20
	maxLocalSecondaryIndexes  = 5
)

// msgThroughputUnchanged refuses the throughput that a table or an index
// already has. The first two verbs name it, as the first sentence and the later
// ones do.
const msgThroughputUnchanged = "The provisioned throughput for %[1]s will not change. " +
	"The requested value equals the current value. " +
	"Current ReadCapacityUnits provisioned for %[2]s: %[3]d. Requested ReadCapacityUnits: %[3]d. " +
	"Current WriteCapacityUnits provisioned for %[2]s: %[4]d. Requested WriteCapacityUnits: %[4]d. " +
	"Refer to the Amazon DynamoDB Developer Guide for current limits and how to request higher limits."

// checkIndexCounts refuses a table with more indexes than DynamoDB's quotas.
func checkIndexCounts(req *CreateTableRequest) error {
	if len(req.GlobalSecondaryIndexes) > maxGlobalSecondaryIndexes {
		return newValidationException(fmt.Sprintf(invalidParametersPrefix+
			"GlobalSecondaryIndex count exceeds the per-table limit of %d", maxGlobalSecondaryIndexes))
	}

	if len(req.LocalSecondaryIndexes) > maxLocalSecondaryIndexes {
		return newValidationException(fmt.Sprintf(invalidParametersPrefix+
			"Number of LocalSecondaryIndexes exceeds per-table limit of %d", maxLocalSecondaryIndexes))
	}

	return nil
}

// updatedCapacityAndIndexes returns a copy of table with the billing mode and
// the global secondary index changes of req, or the refusal of the first that
// cannot be made. table is not modified.
func updatedCapacityAndIndexes(table *Table, req *UpdateTableRequest) (*Table, error) {
	next := cloneTable(table)
	// Ahead of the indexes: a new one is checked against the new billing mode.
	if err := switchBillingMode(next, req.BillingMode, req.ProvisionedThroughput); err != nil {
		return nil, err
	}

	stays := ""
	if mode := sourceBillingMode(table); mode == sourceBillingMode(next) {
		stays = mode
	}

	if err := refuseIndexUpdates(table, stays, req.GlobalSecondaryIndexUpdates); err != nil {
		return nil, err
	}

	if len(req.GlobalSecondaryIndexUpdates) > 0 {
		if err := updateIndexes(next, req.AttributeDefinitions, req.GlobalSecondaryIndexUpdates); err != nil {
			return nil, err
		}
	}

	// Last, because the same request states the throughput of the indexes.
	if sourceBillingMode(table) == billingModePayPerRequest && sourceBillingMode(next) == billingModeProvisioned {
		if err := requireIndexThroughput(next); err != nil {
			return nil, err
		}
	}

	return next, nil
}

// switchBillingMode puts table in mode, or keeps its mode when mode is empty,
// and gives it throughput. An on-demand table takes no throughput and keeps
// none; a table switched to provisioned capacity needs one, and a provisioned
// table refuses the one it has.
func switchBillingMode(table *Table, mode string, throughput *ProvisionedThroughput) error {
	switch cmp.Or(mode, sourceBillingMode(table)) {
	case billingModePayPerRequest:
		if throughput != nil {
			return newValidationException(invalidParametersPrefix +
				"Neither ReadCapacityUnits nor WriteCapacityUnits can be specified when BillingMode is PAY_PER_REQUEST")
		}

		dropThroughput(table)
	case billingModeProvisioned:
		if sourceBillingMode(table) != billingModeProvisioned {
			if throughput == nil {
				return newValidationException(invalidParametersPrefix +
					"ReadCapacityUnits and WriteCapacityUnits must both be specified when BillingMode is PROVISIONED")
			}

			// What an on-demand table may still store is not a throughput it has.
			dropThroughput(table)
		}

		if throughput == nil {
			break
		}

		if err := validateThroughput(throughput); err != nil {
			return err
		}

		if err := refuseUnchanged(table.ProvisionedThroughput, throughput, "the table", "the table"); err != nil {
			return err
		}

		table.ProvisionedThroughput = clonePtr(throughput)
	default:
		return newValidationException(fmt.Sprintf(validationErrorPrefix+
			"Value '%s' at 'billingMode' failed to satisfy constraint: "+
			"Member must satisfy enum value set: [PROVISIONED, PAY_PER_REQUEST]", mode))
	}

	if mode != "" {
		table.BillingMode = mode
	}

	return nil
}

// dropThroughput removes the throughput of table and of its global indexes.
func dropThroughput(table *Table) {
	table.ProvisionedThroughput = nil

	for i := range table.GlobalSecondaryIndexes {
		table.GlobalSecondaryIndexes[i].ProvisionedThroughput = nil
	}
}

// refuseUnchanged refuses the throughput given when it is the current one.
// subject and name are how msgThroughputUnchanged names the table or index.
func refuseUnchanged(current, given *ProvisionedThroughput, subject, name string) error {
	if current == nil || *current != *given {
		return nil
	}

	return newValidationException(fmt.Sprintf(msgThroughputUnchanged,
		subject, name, given.ReadCapacityUnits, given.WriteCapacityUnits))
}

// requireIndexThroughput refuses a table that has a global index without a
// throughput, as a switch to provisioned capacity does. A stated one has been
// validated where it was applied.
func requireIndexThroughput(table *Table) error {
	for _, index := range table.GlobalSecondaryIndexes {
		if index.ProvisionedThroughput == nil {
			return newValidationException(invalidParametersPrefix +
				"ProvisionedThroughput must be specified for index: " + index.IndexName)
		}
	}

	return nil
}

// refuseIndexUpdates refuses the Update entries of updates that table cannot
// take: two for one index, and those that do not fit billingMode, the mode the
// table stays in, or "" when the request switches it. An index that table does
// not have is left to updateIndexes.
func refuseIndexUpdates(table *Table, billingMode string, updates []GlobalSecondaryIndexUpdate) error {
	updated := make(map[string]bool, len(updates))

	for i := range updates {
		change := updates[i].Update
		if change == nil {
			continue
		}

		if _, err := findGlobalIndex(table, change.IndexName); err != nil {
			continue
		}

		if updated[change.IndexName] {
			return newValidationException(invalidParametersPrefix +
				"Only one global secondary index update per index is allowed simultaneously. Index: " + change.IndexName)
		}

		updated[change.IndexName] = true

		if err := refuseThroughputOfMode(billingMode, change); err != nil {
			return err
		}
	}

	return nil
}

// refuseThroughputOfMode refuses an index update whose throughput does not fit
// billingMode. It refuses nothing for "".
func refuseThroughputOfMode(billingMode string, change *GlobalSecondaryIndexChange) error {
	onDemand := change.OnDemandThroughput

	switch billingMode {
	case billingModePayPerRequest:
		if change.ProvisionedThroughput != nil || onDemand == nil && change.WarmThroughput == nil {
			return newValidationException(invalidParametersPrefix + "The only Updates for index: " + change.IndexName +
				" when TableThroughputMode is PAY_PER_REQUEST can be to OnDemandThroughput, WarmThroughput")
		}
	case billingModeProvisioned:
		if onDemand == nil || onDemand.MaxReadRequestUnits == nil && onDemand.MaxWriteRequestUnits == nil {
			return nil
		}

		// DynamoDB names the read ceiling when both are stated.
		member := "MaxReadRequestUnits"
		if onDemand.MaxReadRequestUnits == nil {
			member = "MaxWriteRequestUnits"
		}

		return newValidationException(invalidParametersPrefix + member + " for OnDemandThroughput for index : " +
			change.IndexName + " cannot be specified when table BillingMode is PROVISIONED")
	}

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
		return setIndexThroughput(table, update.Update)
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

// setIndexThroughput gives a global index of table the throughput that change
// states, if it states one.
func setIndexThroughput(table *Table, change *GlobalSecondaryIndexChange) error {
	at, err := findGlobalIndex(table, change.IndexName)
	if err != nil || change.ProvisionedThroughput == nil {
		return err
	}

	index := table.GlobalSecondaryIndexes[at]
	current := index.ProvisionedThroughput
	index.ProvisionedThroughput = clonePtr(change.ProvisionedThroughput)

	if err := validateIndexThroughput(sourceBillingMode(table), &index); err != nil {
		return err
	}

	if err := refuseUnchanged(current, change.ProvisionedThroughput, "the index "+index.IndexName, "index "+index.IndexName); err != nil {
		return err
	}

	table.GlobalSecondaryIndexes[at] = index

	return nil
}

// createIndex adds index to table. Its name has to be new, and the request has
// to declare each of its key attributes, the table's own included.
func createIndex(table *Table, declared []AttributeDefinition, index *GlobalSecondaryIndex) error {
	if slices.ContainsFunc(secondaryIndexes(table), func(i secondaryIndex) bool { return i.name == index.IndexName }) {
		return newValidationException(invalidParametersPrefix + "Duplicate index name: " + index.IndexName)
	}

	if len(table.GlobalSecondaryIndexes) >= maxGlobalSecondaryIndexes {
		return &TableError{
			Code: errCodeLimitExceeded,
			Message: fmt.Sprintf("Subscriber limit exceeded: "+
				"Number of global secondary indexes exceeds per-table limit of %d", maxGlobalSecondaryIndexes),
		}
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
