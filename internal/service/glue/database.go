package glue

import (
	"context"
	"fmt"
	"maps"
)

// CreateDatabase creates a new database. One with a TargetDatabase is a resource
// link, whose target need not exist.
func (s *MemoryStorage) CreateDatabase(_ context.Context, catalogID string, input *DatabaseInput) error {
	if err := validateName("Database", input.Name); err != nil {
		return err
	}

	if len(input.Tags) > maxTags {
		return invalidInput("A resource has at most %d tags", maxTags)
	}

	if input.TargetDatabase != nil && input.TargetDatabase.DatabaseName == "" {
		return invalidInput("TargetDatabase needs a DatabaseName")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key := databaseKey(catalogID, input.Name)

	if _, exists := s.Databases[key]; exists {
		return &Error{Code: errAlreadyExists, Message: fmt.Sprintf("Database %s already exists", foldName(input.Name))}
	}

	db := &Database{DatabaseInput: *clone(input), CreateTime: now(), CatalogID: catalogOf(catalogID)}
	db.Name = foldName(input.Name)

	s.Databases[key] = db

	if len(input.Tags) > 0 {
		s.Tags["database/"+key] = maps.Clone(input.Tags)
	}

	s.saveLocked()

	return nil
}

// databaseLocked returns the stored database of that name, which may be a
// resource link.
func (s *MemoryStorage) databaseLocked(catalogID, name string) (*Database, error) {
	db, exists := s.Databases[databaseKey(catalogID, name)]
	if !exists {
		return nil, notFound("Database %s not found", foldName(name))
	}

	return db, nil
}

// resolveDatabaseLocked returns the database whose tables the name means: the
// target of a resource link, else the database itself. linked reports the former.
// Only one link is followed, as AWS does.
func (s *MemoryStorage) resolveDatabaseLocked(catalogID, name string) (db *Database, linked bool, err error) {
	db, err = s.databaseLocked(catalogID, name)
	if err != nil || db.TargetDatabase == nil {
		return db, false, err
	}

	db, err = s.databaseLocked(db.TargetDatabase.CatalogID, db.TargetDatabase.DatabaseName)

	return db, true, err
}

// GetDatabase retrieves a database. A resource link answers its own properties,
// as AWS does for a caller that has no permission on the target, and kumo grants
// none.
func (s *MemoryStorage) GetDatabase(_ context.Context, catalogID, name string) (*Database, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	db, err := s.databaseLocked(catalogID, name)
	if err != nil {
		return nil, err
	}

	return clone(db), nil
}

// GetDatabases returns a page of the databases of the catalog, in name order.
func (s *MemoryStorage) GetDatabases(_ context.Context, catalogID string, maxResults int32, nextToken string) ([]*Database, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	byName := make(map[string]*Database)

	for _, db := range s.Databases {
		if db.CatalogID == catalogOf(catalogID) {
			byName[db.Name] = db
		}
	}

	page, next, err := pageOf(byName, "databases of "+catalogOf(catalogID), maxResults, nextToken)
	if err != nil {
		return nil, "", err
	}

	for i := range page {
		page[i] = clone(page[i])
	}

	return page, next, nil
}

// UpdateDatabase replaces the properties of a database, or those of the target
// of a resource link. A database cannot be renamed, nor a link pointed elsewhere.
func (s *MemoryStorage) UpdateDatabase(_ context.Context, catalogID, name string, input *DatabaseInput) error {
	if input == nil {
		return invalidInput("DatabaseInput is required")
	}

	if input.Name != "" && foldName(input.Name) != foldName(name) {
		return invalidInput("Database %s cannot be renamed", foldName(name))
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	named, err := s.databaseLocked(catalogID, name)
	if err != nil {
		return err
	}

	if input.TargetDatabase != nil && (named.TargetDatabase == nil || *input.TargetDatabase != *named.TargetDatabase) {
		return invalidInput("TargetDatabase of database %s cannot be changed", named.Name)
	}

	db, _, err := s.resolveDatabaseLocked(catalogID, name)
	if err != nil {
		return err
	}

	next := clone(input)
	next.Name, next.TargetDatabase = db.Name, db.TargetDatabase
	db.DatabaseInput = *next

	s.saveLocked()

	return nil
}

// DeleteDatabase deletes a database with its tables. Deleting a resource link
// leaves its target alone.
func (s *MemoryStorage) DeleteDatabase(_ context.Context, catalogID, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.databaseLocked(catalogID, name); err != nil {
		return err
	}

	delete(s.Databases, databaseKey(catalogID, name))
	maps.DeleteFunc(s.Tables, func(_ string, table *Table) bool { return table.in(catalogID, name) })
	s.dropOrphanedLocked()

	s.saveLocked()

	return nil
}
