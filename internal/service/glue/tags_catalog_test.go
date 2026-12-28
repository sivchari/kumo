package glue

import (
	"bytes"
	"errors"
	"log"
	"log/slog"
	"maps"
	"strings"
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

	// The ARN of the catalog without the database now reaches the default one.
	assertTags(t, store, own, map[string]string{catalogTag: defaultCatalogID})
	assertTags(t, store, other, map[string]string{catalogTag: defaultCatalogID})
	assertTags(t, store, catalogARN(otherCatalog, "table/db/t"), map[string]string{})
}

// An ARN can name an account other than the catalog a database is stored under:
// clients write any, and Terraform writes its own whatever the catalog_id is.
func TestTags_CatalogOfARN(t *testing.T) {
	t.Parallel()

	const third = "222222222222"

	tests := []struct {
		name     string
		catalogs []string
		account  string
		// want is the catalog that is reached, none when it is empty.
		want string
	}{
		{
			name: "the catalog of the account", catalogs: []string{defaultCatalogID, otherCatalog},
			account: otherCatalog, want: otherCatalog,
		},
		{
			name: "else the default catalog", catalogs: []string{defaultCatalogID, otherCatalog},
			account: third, want: defaultCatalogID,
		},
		{name: "else the only catalog", catalogs: []string{otherCatalog}, account: third, want: otherCatalog},
		{name: "not one of several", catalogs: []string{otherCatalog, third}, account: service.AccountID()},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			store := NewMemoryStorage()

			for _, catalog := range test.catalogs {
				tags := map[string]string{catalogTag: catalog}
				if err := store.CreateDatabase(t.Context(), catalog, &DatabaseInput{Name: "db", Tags: tags}); err != nil {
					t.Fatal(err)
				}

				if err := store.CreateTable(t.Context(), catalog, "db", &TableInput{Name: "t"}); err != nil {
					t.Fatal(err)
				}

				if err := store.TagResource(t.Context(), catalogARN(catalog, "table/db/t"), tags); err != nil {
					t.Fatal(err)
				}
			}

			var want map[string]string
			if test.want != "" {
				want = map[string]string{catalogTag: test.want}
			}

			assertTags(t, store, catalogARN(test.account, "database/db"), want)
			assertTags(t, store, catalogARN(test.account, "table/db/t"), want)
		})
	}
}

// Loading drops the tags of what does not exist, and the next save loses them,
// so each is logged.
func TestMemoryStorage_UnmarshalJSON_LogsDroppedTags(t *testing.T) {
	logs := captureLog(t)
	kept, dropped := catalogARN(otherCatalog, "database/db"), catalogARN(otherCatalog, "database/gone")

	data := snapshotOf(t, map[string]*Database{databaseKey("", "db"): {Name: "db"}}, map[string]map[string]string{
		kept:    {catalogTag: "kept"},
		dropped: {catalogTag: "lost"},
	})

	store := NewMemoryStorage()
	if err := store.UnmarshalJSON(data); err != nil {
		t.Fatal(err)
	}

	assertTags(t, store, kept, map[string]string{catalogTag: "kept"})

	if got := logs.String(); !strings.Contains(got, dropped) || !strings.Contains(got, "lost") || strings.Contains(got, kept) {
		t.Errorf("log = %q, want the dropped tags of %s only", got, dropped)
	}
}

// snapshotOf returns the saved state of the databases and the tags, which are
// kept under the keys given.
func snapshotOf(t *testing.T, databases map[string]*Database, tags map[string]map[string]string) []byte {
	t.Helper()

	store := NewMemoryStorage()
	store.Databases, store.Tags = databases, tags

	data, err := store.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}

	return data
}

// captureLog collects what the default logger writes until the test ends. The
// log package's output and flags are restored too, as setting the original
// logger back does not do that.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()

	var logs bytes.Buffer

	logger, output, flags := slog.Default(), log.Writer(), log.Flags()

	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() {
		slog.SetDefault(logger)
		log.SetOutput(output)
		log.SetFlags(flags)
	})

	return &logs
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

	tags := map[string]map[string]string{
		catalogARN(otherCatalog, "database/db"): {catalogTag: otherValue},
	}
	for _, region := range []string{"us-west-2", "us-east-1", "eu-west-1", "ap-northeast-1"} {
		tags["arn:aws:glue:"+region+":"+service.AccountID()+":database/db"] = map[string]string{"region": region}
	}

	data := snapshotOf(t, map[string]*Database{
		databaseKey("", "db"):           {Name: "db"},
		databaseKey(otherCatalog, "db"): {Name: "db", CatalogID: otherCatalog},
	}, tags)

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
