//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/glue"
	"github.com/aws/aws-sdk-go-v2/service/glue/types"
	"github.com/sivchari/golden"
)

// glueCatalog is a catalog of a test, so that no other test adds to its lists.
type glueCatalog struct {
	client *glue.Client
	id     *string
}

func (c glueCatalog) createDatabases(t *testing.T, names ...string) {
	t.Helper()

	for _, name := range names {
		_, err := c.client.CreateDatabase(t.Context(), &glue.CreateDatabaseInput{
			CatalogId:     c.id,
			DatabaseInput: &types.DatabaseInput{Name: aws.String(name)},
		})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = c.client.DeleteDatabase(context.Background(), &glue.DeleteDatabaseInput{CatalogId: c.id, Name: aws.String(name)})
		})
	}
}

func (c glueCatalog) createTables(t *testing.T, database string, names ...string) {
	t.Helper()

	for _, name := range names {
		_, err := c.client.CreateTable(t.Context(), &glue.CreateTableInput{
			CatalogId:    c.id,
			DatabaseName: aws.String(database),
			TableInput:   &types.TableInput{Name: aws.String(name)},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// databases returns a page of two database names and the next token.
func (c glueCatalog) databases(t *testing.T, token *string) ([]string, *string) {
	t.Helper()

	out, err := c.client.GetDatabases(t.Context(), &glue.GetDatabasesInput{
		CatalogId:  c.id,
		MaxResults: aws.Int32(2),
		NextToken:  token,
	})
	if err != nil {
		t.Fatal(err)
	}

	names := []string{}
	for _, database := range out.DatabaseList {
		names = append(names, aws.ToString(database.Name))
	}

	return names, out.NextToken
}

// tables returns a page of two table names and the next token.
func (c glueCatalog) tables(t *testing.T, database string, token *string) ([]string, *string) {
	t.Helper()

	out, err := c.client.GetTables(t.Context(), &glue.GetTablesInput{
		CatalogId:    c.id,
		DatabaseName: aws.String(database),
		MaxResults:   aws.Int32(2),
		NextToken:    token,
	})
	if err != nil {
		t.Fatal(err)
	}

	names := []string{}
	for _, table := range out.TableList {
		names = append(names, aws.ToString(table.Name))
	}

	return names, out.NextToken
}

func TestGlue_PageDatabasesAndTables(t *testing.T) {
	c := glueCatalog{client: newGlueClient(t), id: aws.String(uniqueName("zz-page"))}
	ctx := t.Context()

	c.createDatabases(t, "d", "b", "e", "a", "c")

	got := map[string]any{}

	first, token := c.databases(t, nil)
	got["1 databases"] = first

	// The page the token names starts after "c" goes away, and "aa" sorts
	// before it.
	if _, err := c.client.DeleteDatabase(ctx, &glue.DeleteDatabaseInput{CatalogId: c.id, Name: aws.String("c")}); err != nil {
		t.Fatal(err)
	}

	c.createDatabases(t, "aa")

	second, last := c.databases(t, token)
	got["2 databases after a delete"] = second
	got["3 token after the last page"] = aws.ToString(last)

	c.createTables(t, "a", "t3", "t1", "t2")

	first, token = c.tables(t, "a", nil)
	got["4 tables"] = first

	second, last = c.tables(t, "a", token)
	got["5 tables"] = second
	got["6 token after the last page"] = aws.ToString(last)

	if _, err := c.client.DeleteDatabase(ctx, &glue.DeleteDatabaseInput{CatalogId: c.id, Name: aws.String("a")}); err != nil {
		t.Fatal(err)
	}

	c.createDatabases(t, "a")

	got["7 tables of the database created again"], _ = c.tables(t, "a", nil)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

func TestGlue_ListRefusals(t *testing.T) {
	c := glueCatalog{client: newGlueClient(t), id: aws.String(uniqueName("zz-refuse"))}
	ctx := t.Context()

	c.createDatabases(t, "a", "b", "c")

	_, databaseToken := c.databases(t, nil)
	databases := func(size *int32, token *string) pageSizeRefusal {
		_, err := c.client.GetDatabases(ctx, &glue.GetDatabasesInput{CatalogId: c.id, MaxResults: size, NextToken: token})

		return pageSizeRefusalOf(t, err)
	}
	tables := func(database string, token *string) pageSizeRefusal {
		_, err := c.client.GetTables(ctx, &glue.GetTablesInput{CatalogId: c.id, DatabaseName: aws.String(database), NextToken: token})

		return pageSizeRefusalOf(t, err)
	}

	got := map[string]pageSizeRefusal{
		"1 MaxResults 0":          databases(aws.Int32(0), nil),
		"2 MaxResults 101":        databases(aws.Int32(101), nil),
		"3 broken token":          databases(nil, aws.String(strings.Repeat("!", 4))),
		"4 token of another list": tables("a", databaseToken),
		"5 tables of no database": tables("zz-missing", nil),
	}

	golden.New(t).Assert(t.Name(), got)
}
