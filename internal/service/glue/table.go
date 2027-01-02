package glue

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
)

// concurrentModification is the message AWS refuses an outdated VersionId with.
const concurrentModification = "Update table failed due to concurrent modifications."

// CreateTable creates a new table. Through a database resource link it is
// created in the target, and one with a TargetTable is a resource link itself.
func (s *MemoryStorage) CreateTable(_ context.Context, catalogID, databaseName string, input *TableInput) error {
	if err := validateName("Table", input.Name); err != nil {
		return err
	}

	if err := validateKeyTypes(input.PartitionKeys); err != nil {
		return err
	}

	if err := validateIndexes(input.PartitionIndexes, input.PartitionKeys); err != nil {
		return err
	}

	if target := input.TargetTable; target != nil && (target.DatabaseName == "" || target.Name == "") {
		return invalidInput("TargetTable needs a DatabaseName and a Name")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	db, linked, err := s.resolveDatabaseLocked(catalogID, databaseName)
	if err != nil {
		return err
	}

	if linked && input.TargetTable != nil {
		return invalidInput("A table resource link cannot be created through a database resource link")
	}

	key := tableKey(db.CatalogID, db.Name, input.Name)

	if _, exists := s.Tables[key]; exists {
		return &Error{Code: errAlreadyExists, Message: fmt.Sprintf("Table %s already exists", foldName(input.Name))}
	}

	created := now()
	table := &Table{
		TableInput:   *clone(input),
		DatabaseName: db.Name,
		CatalogID:    db.CatalogID,
		CreateTime:   created,
		UpdateTime:   created,
		VersionID:    "0",
	}
	table.Name = foldName(input.Name)

	s.Tables[key] = table

	if len(input.PartitionIndexes) > 0 {
		s.PartitionIndexes[key] = *clone(&input.PartitionIndexes)
	}

	s.saveLocked()

	return nil
}

// findTableLocked returns the stored table of that name, which may be a resource
// link, following a database resource link. linked reports that it did.
func (s *MemoryStorage) findTableLocked(catalogID, databaseName, name string) (table *Table, linked bool, err error) {
	db, linked, err := s.resolveDatabaseLocked(catalogID, databaseName)
	if err != nil {
		return nil, false, err
	}

	table, exists := s.Tables[tableKey(db.CatalogID, db.Name, name)]
	if !exists {
		return nil, false, notFound("Table %s not found", foldName(name))
	}

	return table, linked, nil
}

// targetLocked returns the table a resource link points at.
func (s *MemoryStorage) targetLocked(link *Table) (*Table, error) {
	target := link.TargetTable

	table, exists := s.Tables[tableKey(target.CatalogID, target.DatabaseName, target.Name)]
	if !exists {
		return nil, notFound("Table %s not found", foldName(target.Name))
	}

	return table, nil
}

// asLink returns the properties of the target under the names of the link.
func asLink(target, link *Table) *Table {
	view := clone(target)
	view.Name, view.DatabaseName, view.CatalogID = link.Name, link.DatabaseName, link.CatalogID
	view.TargetTable = clone(link.TargetTable)

	return view
}

// tableViewLocked returns what a read of the name answers, and the stored table
// that holds it: a table resource link answers its target's properties, unless a
// database resource link led to it, as only one link is followed.
func (s *MemoryStorage) tableViewLocked(catalogID, databaseName, name string) (view, stored *Table, err error) {
	table, linked, err := s.findTableLocked(catalogID, databaseName, name)
	if err != nil {
		return nil, nil, err
	}

	if table.TargetTable == nil || linked {
		return clone(table), table, nil
	}

	target, err := s.targetLocked(table)
	if err != nil {
		return nil, nil, err
	}

	return asLink(target, table), target, nil
}

// GetTable retrieves a table.
func (s *MemoryStorage) GetTable(_ context.Context, catalogID, databaseName, name string) (*Table, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	view, _, err := s.tableViewLocked(catalogID, databaseName, name)

	return view, err
}

// GetTables returns a page of the tables of the database that opts select, in
// name order. A table resource link whose target is gone answers itself.
func (s *MemoryStorage) GetTables(_ context.Context, catalogID, databaseName string, maxResults int32, nextToken string, opts ...GetTablesOption) ([]*Table, string, error) {
	var query tablesQuery
	for _, opt := range opts {
		opt(&query)
	}

	matches, err := nameMatcher(query.expression)
	if err != nil {
		return nil, "", err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	db, linked, err := s.resolveDatabaseLocked(catalogID, databaseName)
	if err != nil {
		return nil, "", err
	}

	byName := make(map[string]*Table)

	for _, table := range s.Tables {
		if table.in(db.CatalogID, db.Name) && matches(table.Name) {
			byName[table.Name] = table
		}
	}

	list := fmt.Sprintf("tables of %s matching %q", databaseKey(catalogID, databaseName), query.expression)

	page, next, err := pageOf(byName, list, maxResults, nextToken)
	if err != nil {
		return nil, "", err
	}

	for i, table := range page {
		page[i] = clone(table)

		if table.TargetTable == nil || linked {
			continue
		}

		if target, err := s.targetLocked(table); err == nil {
			page[i] = asLink(target, table)
		}
	}

	return page, next, nil
}

// UpdateTable replaces a table with input, and archives what it was unless
// skipArchive. A versionID other than that of the table is refused. Through a
// resource link the target is updated.
func (s *MemoryStorage) UpdateTable(_ context.Context, catalogID, databaseName string, input *TableInput, versionID string, skipArchive bool) error {
	if input == nil {
		return invalidInput("TableInput is required")
	}

	if err := validateKeyTypes(input.PartitionKeys); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	table, linked, err := s.findTableLocked(catalogID, databaseName, input.Name)
	if err != nil {
		return err
	}

	if input.TargetTable != nil && (table.TargetTable == nil || *input.TargetTable != *table.TargetTable) {
		return invalidInput("TargetTable of table %s cannot be changed", table.Name)
	}

	if table.TargetTable != nil {
		if linked {
			return invalidInput("A table cannot be updated through both a database and a table resource link")
		}

		table, err = s.targetLocked(table)
		if err != nil {
			return err
		}
	}

	if versionID != "" && versionID != table.VersionID {
		return &Error{Code: errConcurrentModification, Message: concurrentModification}
	}

	key := keyOf(table)
	next := &Table{
		TableInput:   *clone(input),
		DatabaseName: table.DatabaseName,
		CatalogID:    table.CatalogID,
		CreateTime:   table.CreateTime,
		UpdateTime:   now(),
		VersionID:    strconv.Itoa(versionNumber(table) + 1),
	}
	next.Name, next.TargetTable = table.Name, table.TargetTable

	if !skipArchive {
		s.TableVersions[key] = append(s.TableVersions[key], table)
	}

	s.Tables[key] = next

	s.saveLocked()

	return nil
}

// DeleteTable deletes a table with its versions. Deleting a resource link leaves
// its target alone.
func (s *MemoryStorage) DeleteTable(_ context.Context, catalogID, databaseName, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	table, _, err := s.findTableLocked(catalogID, databaseName, name)
	if err != nil {
		return err
	}

	delete(s.Tables, keyOf(table))
	s.dropOrphanedLocked()

	s.saveLocked()

	return nil
}

// versionNumber returns the VersionId of a table as the number it counts.
func versionNumber(t *Table) int {
	n, err := strconv.Atoi(t.VersionID)
	if err != nil {
		return 0
	}

	return n
}

// versionOf returns the version of that id among the archived ones and the
// current one.
func versionOf(current *Table, archived []*Table, versionID string) (*Table, error) {
	if versionID == "" || versionID == current.VersionID {
		return current, nil
	}

	i := slices.IndexFunc(archived, func(t *Table) bool { return t.VersionID == versionID })
	if i < 0 {
		return nil, notFound("Version %s of table %s not found", versionID, current.Name)
	}

	return archived[i], nil
}

// tableVersion returns the version a table is, under the names of the view it
// was asked through.
func tableVersion(table, view *Table) *TableVersion {
	answer := clone(table)
	answer.Name, answer.DatabaseName, answer.CatalogID = view.Name, view.DatabaseName, view.CatalogID
	answer.TargetTable = view.TargetTable

	return &TableVersion{Table: answer, VersionID: table.VersionID}
}

// GetTableVersion returns a version of a table, the current one when versionID is
// empty.
func (s *MemoryStorage) GetTableVersion(_ context.Context, catalogID, databaseName, tableName, versionID string) (*TableVersion, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	view, stored, err := s.tableViewLocked(catalogID, databaseName, tableName)
	if err != nil {
		return nil, err
	}

	version, err := versionOf(stored, s.TableVersions[keyOf(stored)], versionID)
	if err != nil {
		return nil, err
	}

	return tableVersion(version, view), nil
}

// GetTableVersions returns a page of the versions of a table, the current one
// first.
func (s *MemoryStorage) GetTableVersions(_ context.Context, catalogID, databaseName, tableName string, maxResults int32, nextToken string) ([]*TableVersion, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	view, stored, err := s.tableViewLocked(catalogID, databaseName, tableName)
	if err != nil {
		return nil, "", err
	}

	// The keys sort the newest version first.
	newestFirst := make(map[string]*Table)
	for _, version := range append(slices.Clone(s.TableVersions[keyOf(stored)]), stored) {
		newestFirst[fmt.Sprintf("%019d", math.MaxInt64-versionNumber(version))] = version
	}

	page, next, err := pageOf(newestFirst, "versions of "+tableKey(catalogID, databaseName, tableName), maxResults, nextToken)
	if err != nil {
		return nil, "", err
	}

	versions := make([]*TableVersion, 0, len(page))
	for _, version := range page {
		versions = append(versions, tableVersion(version, view))
	}

	return versions, next, nil
}

// DeleteTableVersion deletes an archived version of a table.
func (s *MemoryStorage) DeleteTableVersion(_ context.Context, catalogID, databaseName, tableName, versionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	table, _, err := s.findTableLocked(catalogID, databaseName, tableName)
	if err != nil {
		return err
	}

	if versionID == table.VersionID {
		return invalidInput("Version %s is the current version of table %s", versionID, table.Name)
	}

	key := keyOf(table)
	if _, err := versionOf(table, s.TableVersions[key], versionID); err != nil {
		return err
	}

	s.TableVersions[key] = slices.DeleteFunc(slices.Clone(s.TableVersions[key]), func(t *Table) bool { return t.VersionID == versionID })

	s.saveLocked()

	return nil
}
