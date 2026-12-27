package glue

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// arnParts is the number of colon-separated parts of an ARN, the last one naming
// the resource.
const arnParts = 6

// splitARN returns the account and the resource of an ARN. A string that is no
// ARN is a resource of no account.
func splitARN(resourceArn string) (account, resource string) {
	parts := strings.SplitN(resourceArn, ":", arnParts)
	if len(parts) < arnParts || parts[0] != "arn" {
		return "", resourceArn
	}

	return parts[4], parts[5]
}

// tagKeyLocked returns what the tags of the resource that resourceArn names are
// stored under: its kind and its key among the resources of that kind, such as
// "database/default/sales" or "job/etl". The region is left out, as kumo keeps
// one set of resources for all of them. The caller must hold the lock.
func (s *MemoryStorage) tagKeyLocked(resourceArn string) string {
	account, resource := splitARN(resourceArn)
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
// database: the one of that name, except that kumo's own account stands for the
// default catalog unless the database was created with the account as its
// CatalogId. The caller must hold the lock.
func (s *MemoryStorage) arnCatalogLocked(account, database string) string {
	if _, explicit := s.Databases[databaseKey(account, database)]; account == service.AccountID() && !explicit {
		return ""
	}

	return account
}

// existsLocked reports whether the database, table or job of a tag key exists.
// kumo has no other Glue resource to check. The caller must hold the lock.
func (s *MemoryStorage) existsLocked(key string) bool {
	kind, name, _ := strings.Cut(key, "/")
	exists := true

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
	key := s.tagKeyLocked(resourceArn)
	if s.existsLocked(key) {
		return key, nil
	}

	_, resource := splitARN(resourceArn)
	kind, name, _ := strings.Cut(resource, "/")

	return "", &Error{Code: errEntityNotFound, Message: fmt.Sprintf("%s %s not found", kind, name)}
}

// dropOrphanedTagsLocked removes the tags of resources that do not exist, so a
// later resource of the same name starts without them. The caller must hold the
// lock.
func (s *MemoryStorage) dropOrphanedTagsLocked() {
	maps.DeleteFunc(s.Tags, func(key string, _ map[string]string) bool { return !s.existsLocked(key) })
}

// rekeyTagsLocked moves the tags that a snapshot written before holds under an
// ARN to the key they are looked up by. Several ARNs can name one resource; they
// are merged in the order of the ARNs, so that the result does not depend on the
// map. The caller must hold the lock.
func (s *MemoryStorage) rekeyTagsLocked() {
	tags := make(map[string]map[string]string, len(s.Tags))

	for _, stored := range slices.Sorted(maps.Keys(s.Tags)) {
		key := stored
		if strings.HasPrefix(stored, "arn:") {
			key = s.tagKeyLocked(stored)
		}

		if tags[key] == nil {
			tags[key] = map[string]string{}
		}

		maps.Copy(tags[key], s.Tags[stored])
	}

	s.Tags = tags
}
