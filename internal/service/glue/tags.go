package glue

import (
	"fmt"
	"maps"
	"strings"
)

// arnParts is the number of colon-separated parts of an ARN, the last one naming
// the resource.
const arnParts = 6

// tagKey returns what the tags of a resource are stored under: what its ARN
// names, such as "database/sales" or "job/etl". kumo keeps one set of resources
// for every region and account, so those parts are left out. A string that is no
// ARN is its own key.
func tagKey(resourceArn string) string {
	parts := strings.SplitN(resourceArn, ":", arnParts)
	if len(parts) < arnParts {
		return resourceArn
	}

	return parts[arnParts-1]
}

// checkResourceLocked fails when resourceArn, or the tag key of one, names a
// database, table or job that does not exist. kumo has no other Glue resource to
// check. The caller must hold the lock.
func (s *MemoryStorage) checkResourceLocked(resourceArn string) error {
	kind, name, _ := strings.Cut(tagKey(resourceArn), "/")
	exists := true

	switch kind {
	case "database":
		exists = s.hasDatabaseLocked(name)
	case "table":
		exists = s.hasTableLocked(name)
	case "job":
		_, exists = s.Jobs[name]
	}

	if !exists {
		return &Error{Code: errEntityNotFound, Message: fmt.Sprintf("%s %s not found", kind, name)}
	}

	return nil
}

// hasDatabaseLocked reports whether any catalog has a database of that name.
func (s *MemoryStorage) hasDatabaseLocked(name string) bool {
	for _, db := range s.Databases {
		if db != nil && db.Name == name {
			return true
		}
	}

	return false
}

// hasTableLocked reports whether any catalog has the table that path names as
// database/table.
func (s *MemoryStorage) hasTableLocked(path string) bool {
	database, name, _ := strings.Cut(path, "/")

	for _, table := range s.Tables {
		if table != nil && table.DatabaseName == database && table.Name == name {
			return true
		}
	}

	return false
}

// dropOrphanedTagsLocked removes the tags of resources that do not exist, so a
// later resource of the same name starts without them. The caller must hold the
// lock.
func (s *MemoryStorage) dropOrphanedTagsLocked() {
	maps.DeleteFunc(s.Tags, func(key string, _ map[string]string) bool { return s.checkResourceLocked(key) != nil })
}

// rekeyTagsLocked moves the tags that a snapshot written before holds under the
// whole ARN to the keys they are looked up by. The caller must hold the lock.
func (s *MemoryStorage) rekeyTagsLocked() {
	tags := make(map[string]map[string]string, len(s.Tags))

	for stored, values := range s.Tags {
		key := tagKey(stored)
		if tags[key] == nil {
			tags[key] = map[string]string{}
		}

		maps.Copy(tags[key], values)
	}

	s.Tags = tags
}
