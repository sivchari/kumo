package glue

import (
	"cmp"
	"log/slog"
	"maps"
	"slices"
	"strconv"
)

// legacyCatalogID is the catalog earlier versions kept what a request without a
// CatalogId made under. The catalog of the account is that one now.
const legacyCatalogID = "default"

// legacyDatabaseKey returns the key earlier versions kept a database under, and
// still name it by in the keys of its tags.
func legacyDatabaseKey(catalogID, name string) string {
	return keyEscaper.Replace(cmp.Or(catalogID, legacyCatalogID)) + "/" + keyEscaper.Replace(name)
}

// migrateLocked moves a snapshot of an earlier version to the current layout:
// what was in the catalog of no name is in that of the account, and the names of
// databases and tables are folded to lower case. Where two resources would end
// up with one name, neither is lost: a database of the catalog of no name stays
// reachable under CatalogId "default", and other names get a number.
func (s *MemoryStorage) migrateLocked() {
	renames := map[string]string{}
	databases := s.migrateDatabasesLocked(renames)
	s.migrateTablesLocked(databases, renames)
	s.rekeyTagsLocked(renames)
}

// migrationOrder sorts the names that stay as they are before those that are
// folded, so that only the latter get a number when both exist.
func migrationOrder(a, b string) int {
	folded := func(name string) int {
		if name == foldName(name) {
			return 0
		}

		return 1
	}

	return cmp.Or(cmp.Compare(folded(a), folded(b)), cmp.Compare(a, b))
}

// freeName returns name, or name with the first number that makes it free.
func freeName(name string, taken func(string) bool) string {
	free := name
	for n := 2; taken(free); n++ {
		free = name + "_" + strconv.Itoa(n)
	}

	return free
}

// migrateDatabasesLocked moves the databases and returns them by their legacy
// key. It adds to renames the tag keys that change.
func (s *MemoryStorage) migrateDatabasesLocked(renames map[string]string) map[string]*Database {
	old := slices.Collect(maps.Values(s.Databases))
	old = slices.DeleteFunc(old, func(db *Database) bool { return db == nil })
	legacy := func(db *Database) bool { return cmp.Or(db.CatalogID, legacyCatalogID) == legacyCatalogID }

	// Those of a catalog that was named keep their place.
	slices.SortFunc(old, func(a, b *Database) int {
		if legacy(a) != legacy(b) {
			if legacy(a) {
				return 1
			}

			return -1
		}

		return cmp.Or(migrationOrder(a.Name, b.Name), cmp.Compare(a.CatalogID, b.CatalogID))
	})

	s.Databases = make(map[string]*Database, len(old))
	byLegacyKey := make(map[string]*Database, len(old))

	for _, db := range old {
		before := legacyDatabaseKey(db.CatalogID, db.Name)
		taken := func(catalog, name string) bool { return s.Databases[databaseKey(catalog, name)] != nil }
		catalog, name := db.CatalogID, foldName(db.Name)

		if legacy(db) {
			catalog = catalogOf("")

			if taken(catalog, name) {
				catalog = legacyCatalogID
			}
		}

		name = freeName(name, func(n string) bool { return taken(catalog, n) })

		if name != db.Name || catalog == legacyCatalogID {
			slog.Warn("glue: migrated a database", "name", db.Name, "newName", name, "newCatalogId", catalog)
		}

		db.Name, db.CatalogID = name, catalog
		s.Databases[databaseKey(catalog, name)] = db
		byLegacyKey[before] = db
		renames["database/"+before] = "database/" + databaseKey(catalog, name)
	}

	return byLegacyKey
}

// migrateTablesLocked moves the tables with their databases. Those of a database
// that does not exist are dropped: DeleteDatabase used to leave them behind.
func (s *MemoryStorage) migrateTablesLocked(databases map[string]*Database, renames map[string]string) {
	old := slices.Collect(maps.Values(s.Tables))
	old = slices.DeleteFunc(old, func(t *Table) bool { return t == nil })

	slices.SortFunc(old, func(a, b *Table) int { return migrationOrder(a.Name, b.Name) })

	s.Tables = make(map[string]*Table, len(old))

	for _, table := range old {
		database := legacyDatabaseKey(table.CatalogID, table.DatabaseName)

		db, exists := databases[database]
		if !exists {
			continue
		}

		before := database + "/" + keyEscaper.Replace(table.Name)
		name := freeName(foldName(table.Name), func(n string) bool { return s.Tables[tableKey(db.CatalogID, db.Name, n)] != nil })

		if name != table.Name && name != foldName(table.Name) {
			slog.Warn("glue: migrated a table", "database", db.Name, "name", table.Name, "newName", name)
		}

		table.Name, table.DatabaseName, table.CatalogID = name, db.Name, db.CatalogID
		table.VersionID = cmp.Or(table.VersionID, "0")

		s.Tables[keyOf(table)] = table
		renames["table/"+before] = "table/" + keyOf(table)
	}
}
