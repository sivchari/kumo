package glue

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
)

// arnParts is the number of colon-separated parts of an ARN, the last one naming
// the resource.
const arnParts = 6

// splitARN returns the account and the resource of an ARN of Glue, and whether
// resourceArn is one.
func splitARN(resourceArn string) (account, resource string, ok bool) {
	parts := strings.SplitN(resourceArn, ":", arnParts)
	if len(parts) < arnParts || parts[0] != "arn" || parts[2] != "glue" {
		return "", "", false
	}

	return parts[4], parts[5], true
}

// tagKeyLocked returns what the tags of the resource that resourceArn names are
// stored under: its kind and its key among the resources of that kind, such as
// "database/000000000000/sales" or "job/etl". The region is left out, as kumo
// keeps one set of resources for all of them. The caller must hold the lock.
func (s *MemoryStorage) tagKeyLocked(resourceArn string) string {
	account, resource, _ := splitARN(resourceArn)
	kind, name, _ := strings.Cut(resource, "/")

	switch kind {
	case "database":
		return "database/" + databaseKey(s.arnCatalogLocked(account, name), name)
	case "table":
		database, table, _ := strings.Cut(name, "/")

		return "table/" + tableKey(s.arnCatalogLocked(account, database), database, table)
	default:
		return resource
	}
}

// arnCatalogLocked returns the catalog that an ARN of account means for the
// database: the one of that name if it has the database, else that of kumo's
// account if it does, else the only one that does, and else the one of that
// name. The account of an ARN need not be the catalog the database was created
// in: clients may write any, and Terraform writes its own whatever the
// catalog_id is. The caller must hold the lock.
func (s *MemoryStorage) arnCatalogLocked(account, database string) string {
	for _, catalog := range []string{account, ""} {
		if _, exists := s.Databases[databaseKey(catalog, database)]; exists {
			return catalog
		}
	}

	only, found := account, 0

	for _, db := range s.Databases {
		if db.Name == foldName(database) {
			only, found = db.CatalogID, found+1
		}
	}

	if found != 1 {
		return account
	}

	return only
}

// existsLocked reports whether the resource of a tag key exists. The caller must
// hold the lock.
func (s *MemoryStorage) existsLocked(key string) bool {
	kind, name, _ := strings.Cut(key, "/")
	exists := false

	switch kind {
	case "database":
		_, exists = s.Databases[name]
	case "table":
		_, exists = s.Tables[name]
	case "job":
		_, exists = s.Jobs[name]
	}

	return exists
}

// resourceKeyLocked returns the tag key of the resource that resourceArn names,
// and fails when that resource does not exist. The caller must hold the lock.
func (s *MemoryStorage) resourceKeyLocked(resourceArn string) (string, error) {
	_, resource, ok := splitARN(resourceArn)
	if !ok {
		return "", invalidInput("%q is not an ARN of Glue", resourceArn)
	}

	key := s.tagKeyLocked(resourceArn)
	if s.existsLocked(key) {
		return key, nil
	}

	kind, name, _ := strings.Cut(resource, "/")

	return "", notFound("%s %s not found", kind, name)
}

// dropOrphanedTagsLocked removes the tags of resources that do not exist, so a
// later resource of the same name starts without them. The caller must hold the
// lock.
func (s *MemoryStorage) dropOrphanedTagsLocked() {
	maps.DeleteFunc(s.Tags, func(key string, _ map[string]string) bool { return !s.existsLocked(key) })
}

// rekeyTagsLocked moves the tags of a snapshot of an earlier version to the keys
// they are looked up by: renames holds the keys that changed, and older
// snapshots keep tags under each ARN. Several of those can name one resource;
// they are merged in the order of the ARNs, so that the result does not depend
// on the map. The tags of what does not exist are dropped and logged, as the
// next save loses them. The caller must hold the lock.
func (s *MemoryStorage) rekeyTagsLocked(renames map[string]string) {
	tags := make(map[string]map[string]string, len(s.Tags))

	for _, stored := range slices.Sorted(maps.Keys(s.Tags)) {
		key := stored

		switch renamed, ok := renames[stored]; {
		case strings.HasPrefix(stored, "arn:"):
			key = s.tagKeyLocked(stored)
		case ok:
			key = renamed
		}

		if !s.existsLocked(key) {
			slog.Warn("glue: dropping the tags of a resource that does not exist", "resource", stored, "tags", s.Tags[stored])

			continue
		}

		if tags[key] == nil {
			tags[key] = map[string]string{}
		}

		maps.Copy(tags[key], s.Tags[stored])
	}

	s.Tags = tags
}

// GetTags returns the tags for a resource.
func (s *MemoryStorage) GetTags(_ context.Context, resourceArn string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key, err := s.resourceKeyLocked(resourceArn)
	if err != nil {
		return nil, err
	}

	tags := map[string]string{}
	maps.Copy(tags, s.Tags[key])

	return tags, nil
}

// TagResource adds or overwrites tags on a resource.
func (s *MemoryStorage) TagResource(_ context.Context, resourceArn string, tagsToAdd map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.resourceKeyLocked(resourceArn)
	if err != nil {
		return err
	}

	tags := map[string]string{}
	maps.Copy(tags, s.Tags[key])
	maps.Copy(tags, tagsToAdd)

	// The limit is on what the resource has, not only on what a request adds.
	if len(tags) > maxTags {
		return invalidInput("A resource has at most %d tags", maxTags)
	}

	s.Tags[key] = tags

	s.saveLocked()

	return nil
}

// UntagResource removes tags from a resource.
func (s *MemoryStorage) UntagResource(_ context.Context, resourceArn string, tagsToRemove []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, err := s.resourceKeyLocked(resourceArn)
	if err != nil {
		return err
	}

	for _, tag := range tagsToRemove {
		delete(s.Tags[key], tag)
	}

	s.saveLocked()

	return nil
}
