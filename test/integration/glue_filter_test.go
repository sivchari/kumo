//go:build integration

package integration

import (
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/glue"
)

// How names match is tested beside the matcher.
func TestGlue_GetTablesExpression(t *testing.T) {
	c := newGlueCatalog(t)
	ctx := t.Context()
	c.createDatabases(t, "db")
	c.createTables(t, "db", "orders", "orders_old", "users")

	list := func(expression string) ([]string, error) {
		out, err := c.client.GetTables(ctx, &glue.GetTablesInput{
			CatalogId: c.id, DatabaseName: aws.String("db"), Expression: aws.String(expression),
		})
		if err != nil {
			return nil, err
		}

		names := []string{}
		for _, table := range out.TableList {
			names = append(names, aws.ToString(table.Name))
		}

		return names, nil
	}

	got, err := list("orders*")
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"orders", "orders_old"}; !slices.Equal(got, want) {
		t.Errorf("tables matching orders* = %q, want %q", got, want)
	}

	_, err = list("(")
	assertAPIErrorCode(t, err, "InvalidInputException")
}
