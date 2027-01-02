//go:build integration

package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/glue"
	"github.com/sivchari/golden"
)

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

// tables returns a page of tables, their names and the next token.
func (c glueCatalog) tables(t *testing.T, database string, size *int32, token *string) ([]string, *string) {
	t.Helper()

	out, err := c.client.GetTables(t.Context(), &glue.GetTablesInput{
		CatalogId:    c.id,
		DatabaseName: aws.String(database),
		MaxResults:   size,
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
	c := newGlueCatalog(t)

	c.createDatabases(t, "d", "b", "e", "a", "c")

	got := map[string]any{}

	first, token := c.databases(t, nil)
	got["1 databases"] = first

	// The page the token names starts after "c" goes away, and "aa" sorts
	// before it.
	if err := c.deleteDatabase(t, "c"); err != nil {
		t.Fatal(err)
	}

	c.createDatabases(t, "aa")

	second, last := c.databases(t, token)
	got["2 databases after a delete"] = second
	got["3 token after the last page"] = aws.ToString(last)

	c.createTables(t, "a", "t3", "t1", "t2")

	first, token = c.tables(t, "a", aws.Int32(2), nil)
	got["4 tables"] = first

	second, last = c.tables(t, "a", aws.Int32(2), token)
	got["5 tables"] = second
	got["6 token after the last page"] = aws.ToString(last)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// A request without MaxResults gets 100 items, the most it may ask for.
func TestGlue_DefaultPageSize(t *testing.T) {
	c := newGlueCatalog(t)
	c.createDatabases(t, "db")

	names := make([]string, 101)
	for i := range names {
		names[i] = fmt.Sprintf("t%03d", i)
	}

	c.createTables(t, "db", names...)

	for _, size := range []*int32{nil, aws.Int32(100)} {
		first, token := c.tables(t, "db", size, nil)
		rest, last := c.tables(t, "db", size, token)

		if !slices.Equal(first, names[:100]) || !slices.Equal(rest, names[100:]) || last != nil {
			t.Errorf("MaxResults %v: pages of %d and %d tables, token %v", size, len(first), len(rest), last)
		}
	}
}

func TestGlue_ListRefusals(t *testing.T) {
	c := newGlueCatalog(t)
	ctx := t.Context()

	c.createDatabases(t, "a", "b", "c")
	c.createTables(t, "a", "t1", "t2")
	c.createTables(t, "b", "t1", "t2")

	_, databaseToken := c.databases(t, nil)
	_, tableToken := c.tables(t, "a", aws.Int32(1), nil)
	databases := func(size *int32, token *string) pageSizeRefusal {
		_, err := c.client.GetDatabases(ctx, &glue.GetDatabasesInput{CatalogId: c.id, MaxResults: size, NextToken: token})

		return pageSizeRefusalOf(t, err)
	}
	tables := func(database, expression string, token *string) pageSizeRefusal {
		_, err := c.client.GetTables(ctx, &glue.GetTablesInput{
			CatalogId: c.id, DatabaseName: aws.String(database), Expression: aws.String(expression), NextToken: token,
		})

		return pageSizeRefusalOf(t, err)
	}

	got := map[string]pageSizeRefusal{
		"1 MaxResults 0":                databases(aws.Int32(0), nil),
		"2 MaxResults 101":              databases(aws.Int32(101), nil),
		"3 broken token":                databases(nil, aws.String(strings.Repeat("!", 4))),
		"4 token of another list":       tables("a", "", databaseToken),
		"5 token of another database":   tables("b", "", tableToken),
		"6 token of another expression": tables("a", "t.*", tableToken),
		"7 tables of no database":       tables("zz-missing", "", nil),
	}

	golden.New(t).Assert(t.Name(), got)
}
