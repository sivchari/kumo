package glue

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/sivchari/kumo/internal/service"
)

const (
	// otherCatalog is a catalog that is not the default one.
	otherCatalog = "111111111111"
	catalogTag   = "catalog"
	otherValue   = "other"
)

func catalogARN(account, resource string) string {
	return "arn:aws:glue:us-east-1:" + account + ":" + resource
}

// assertTags checks the tags of the resource, or that it does not exist when
// want is nil.
func assertTags(t *testing.T, store *MemoryStorage, resourceArn string, want map[string]string) {
	t.Helper()

	got, err := store.GetTags(t.Context(), resourceArn)

	if want == nil {
		var glueErr *Error
		if !errors.As(err, &glueErr) || glueErr.Code != errEntityNotFound {
			t.Errorf("GetTags(%s) = %v, %v, want %s", resourceArn, got, err, errEntityNotFound)
		}

		return
	}

	if err != nil || !maps.Equal(got, want) {
		t.Errorf("GetTags(%s) = %v, %v, want %v", resourceArn, got, err, want)
	}
}

// Two catalogs can each have a database and a table of the same name.
func TestTags_PerCatalog(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()

	for catalog, tag := range map[string]string{"": defaultCatalogID, otherCatalog: otherValue} {
		input := &DatabaseInput{Name: "db", Tags: map[string]string{catalogTag: tag}}
		if err := store.CreateDatabase(t.Context(), catalog, input); err != nil {
			t.Fatal(err)
		}

		if err := store.CreateTable(t.Context(), catalog, "db", &TableInput{Name: "t"}); err != nil {
			t.Fatal(err)
		}
	}

	own := catalogARN(service.AccountID(), "database/db")
	other := catalogARN(otherCatalog, "database/db")
	added := map[string]string{"a": "b"}

	assertTags(t, store, own, map[string]string{catalogTag: defaultCatalogID})
	assertTags(t, store, other, map[string]string{catalogTag: otherValue})

	if err := store.TagResource(t.Context(), catalogARN(otherCatalog, "table/db/t"), added); err != nil {
		t.Fatal(err)
	}

	assertTags(t, store, catalogARN(service.AccountID(), "table/db/t"), map[string]string{})
	assertTags(t, store, catalogARN(otherCatalog, "table/db/t"), added)

	if err := store.DeleteDatabase(t.Context(), otherCatalog, "db"); err != nil {
		t.Fatal(err)
	}

	assertTags(t, store, own, map[string]string{catalogTag: defaultCatalogID})
	assertTags(t, store, other, nil)
	assertTags(t, store, catalogARN(otherCatalog, "table/db/t"), nil)
}

// Clients such as Terraform name kumo's account as the CatalogId.
func TestTags_OwnAccountAsCatalogID(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	tags := map[string]string{catalogTag: "explicit"}

	if err := store.CreateDatabase(t.Context(), service.AccountID(), &DatabaseInput{Name: "db", Tags: tags}); err != nil {
		t.Fatal(err)
	}

	assertTags(t, store, catalogARN(service.AccountID(), "database/db"), tags)
}

// Tags written before were kept under each ARN, so one resource can have
// several.
func TestMemoryStorage_UnmarshalJSON_TagsByCatalog(t *testing.T) {
	t.Parallel()

	tags := map[string]any{
		catalogARN(otherCatalog, "database/db"): map[string]string{catalogTag: otherValue},
	}
	for _, region := range []string{"us-west-2", "us-east-1", "eu-west-1", "ap-northeast-1"} {
		tags["arn:aws:glue:"+region+":"+service.AccountID()+":database/db"] = map[string]string{"region": region}
	}

	data, err := json.Marshal(map[string]any{
		"databases": map[string]any{
			"default/db":         map[string]any{"Name": "db"},
			otherCatalog + "/db": map[string]any{"Name": "db", "CatalogID": otherCatalog},
		},
		"tags": tags,
	})
	if err != nil {
		t.Fatal(err)
	}

	// The order a map is walked in differs from one load to the next.
	for range 20 {
		store := NewMemoryStorage()
		if err := store.UnmarshalJSON(data); err != nil {
			t.Fatal(err)
		}

		assertTags(t, store, catalogARN(service.AccountID(), "database/db"), map[string]string{"region": "us-west-2"})
		assertTags(t, store, catalogARN(otherCatalog, "database/db"), map[string]string{catalogTag: otherValue})

		if t.Failed() {
			return
		}
	}
}
