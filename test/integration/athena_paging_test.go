//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena"
	"github.com/sivchari/golden"
)

// athenaWorkGroup is a workgroup of a test, so that no other test adds to its
// executions.
type athenaWorkGroup struct {
	client *athena.Client
	name   *string
}

func newAthenaWorkGroup(t *testing.T) athenaWorkGroup {
	t.Helper()

	g := athenaWorkGroup{client: newAthenaClient(t), name: aws.String(uniqueName("zz-page"))}

	if _, err := g.client.CreateWorkGroup(t.Context(), &athena.CreateWorkGroupInput{Name: g.name}); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = g.client.DeleteWorkGroup(context.Background(), &athena.DeleteWorkGroupInput{
			WorkGroup:             g.name,
			RecursiveDeleteOption: aws.Bool(true),
		})
	})

	return g
}

// start runs a query and returns its ID.
func (g athenaWorkGroup) start(t *testing.T) string {
	t.Helper()

	out, err := g.client.StartQueryExecution(t.Context(), &athena.StartQueryExecutionInput{
		QueryString: aws.String("SELECT 1"),
		WorkGroup:   g.name,
	})
	if err != nil {
		t.Fatal(err)
	}

	return aws.ToString(out.QueryExecutionId)
}

// executions returns a page of two executions, each named by the order it was
// started in, and the next token.
func (g athenaWorkGroup) executions(t *testing.T, labels map[string]string, token *string) ([]string, *string) {
	t.Helper()

	out, err := g.client.ListQueryExecutions(t.Context(), &athena.ListQueryExecutionsInput{
		WorkGroup:  g.name,
		MaxResults: aws.Int32(2),
		NextToken:  token,
	})
	if err != nil {
		t.Fatal(err)
	}

	page := []string{}
	for _, id := range out.QueryExecutionIds {
		page = append(page, labels[id])
	}

	return page, out.NextToken
}

func TestAthena_PageQueryExecutions(t *testing.T) {
	g := newAthenaWorkGroup(t)

	labels := map[string]string{}
	for _, label := range []string{"1st", "2nd", "3rd", "4th", "5th"} {
		labels[g.start(t)] = label
	}

	got := map[string]any{}

	first, token := g.executions(t, labels, nil)
	got["1 first page"] = first

	// An execution started during the walk comes before the token.
	labels[g.start(t)] = "6th"

	second, token := g.executions(t, labels, token)
	got["2 second page"] = second

	last, end := g.executions(t, labels, token)
	got["3 last page"] = last
	got["4 token after the last page"] = aws.ToString(end)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

func TestAthena_PageQueryResults(t *testing.T) {
	g := newAthenaWorkGroup(t)
	ctx := t.Context()
	id := aws.String(g.start(t))

	rows := func(token *string) ([]string, *string) {
		out, err := g.client.GetQueryResults(ctx, &athena.GetQueryResultsInput{
			QueryExecutionId: id,
			MaxResults:       aws.Int32(1),
			NextToken:        token,
		})
		if err != nil {
			t.Fatal(err)
		}

		values := []string{}
		for _, row := range out.ResultSet.Rows {
			values = append(values, aws.ToString(row.Data[0].VarCharValue))
		}

		return values, out.NextToken
	}

	got := map[string]any{}

	first, token := rows(nil)
	got["1 first page"] = first

	second, end := rows(token)
	got["2 second page"] = second
	got["3 token after the last page"] = aws.ToString(end)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

func TestAthena_ListRefusals(t *testing.T) {
	g := newAthenaWorkGroup(t)
	ctx := t.Context()
	id := aws.String(g.start(t))
	g.start(t)

	list := func(input *athena.ListQueryExecutionsInput) pageSizeRefusal {
		_, err := g.client.ListQueryExecutions(ctx, input)

		return pageSizeRefusalOf(t, err)
	}
	results := func(size *int32, token *string) pageSizeRefusal {
		_, err := g.client.GetQueryResults(ctx, &athena.GetQueryResultsInput{QueryExecutionId: id, MaxResults: size, NextToken: token})

		return pageSizeRefusalOf(t, err)
	}

	page, err := g.client.ListQueryExecutions(ctx, &athena.ListQueryExecutionsInput{WorkGroup: g.name, MaxResults: aws.Int32(1)})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), map[string]pageSizeRefusal{
		"1 MaxResults 51":           list(&athena.ListQueryExecutionsInput{MaxResults: aws.Int32(51)}),
		"2 broken token":            list(&athena.ListQueryExecutionsInput{NextToken: aws.String("!!!!")}),
		"3 token of another group":  list(&athena.ListQueryExecutionsInput{NextToken: page.NextToken}),
		"4 no such workgroup":       list(&athena.ListQueryExecutionsInput{WorkGroup: aws.String("zz-missing")}),
		"5 results MaxResults 0":    results(aws.Int32(0), nil),
		"6 results MaxResults 1001": results(aws.Int32(1001), nil),
		"7 results, list token":     results(nil, page.NextToken),
	})
}
