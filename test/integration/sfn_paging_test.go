//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
	sfntypes "github.com/aws/aws-sdk-go-v2/service/sfn/types"
	"github.com/sivchari/golden"
)

const sfnPagingRole = "arn:aws:iam::000000000000:role/test-role"

// maxSFNPages bounds a pagination loop, so that a token which never ends it
// fails the test instead of hanging it.
const maxSFNPages = 200

// sfnListFunc reads one page of a list.
type sfnListFunc func(t *testing.T, maxResults int32, token *string) ([]string, *string, error)

// sfnBoundary is what a list reported around its last item.
type sfnBoundary struct {
	// ExactPageHasNext is for a page that holds exactly every item.
	ExactPageHasNext bool
	// ShortPageHasNext and Rest are for a page one item short of that.
	ShortPageHasNext bool
	Rest             int
}

func TestSFN_ListStateMachinesPaging(t *testing.T) {
	client := newSFNClient(t)
	names := []string{"test-paging-sm-c", "test-paging-sm-a", "test-paging-sm-b"}

	for _, name := range names {
		createPagingStateMachine(t, client, name, `{"StartAt":"Ok","States":{"Ok":{"Type":"Pass","End":true}}}`)
	}

	list := func(t *testing.T, maxResults int32, token *string) ([]string, *string, error) {
		t.Helper()

		out, err := client.ListStateMachines(t.Context(), &sfn.ListStateMachinesInput{
			MaxResults: maxResults, NextToken: token,
		})
		if err != nil {
			return nil, nil, err
		}

		page := make([]string, 0, len(out.StateMachines))
		for _, sm := range out.StateMachines {
			page = append(page, aws.ToString(sm.Name))
		}

		return page, out.NextToken, nil
	}

	assertSFNListPaging(t, list, "test-paging-sm-")
}

func TestSFN_ListActivitiesPaging(t *testing.T) {
	client := newSFNClient(t)

	var arns []*string

	for _, name := range []string{"test-paging-activity-c", "test-paging-activity-a", "test-paging-activity-b"} {
		out, err := client.CreateActivity(t.Context(), &sfn.CreateActivityInput{Name: aws.String(name)})
		if err != nil {
			t.Fatal(err)
		}

		arns = append(arns, out.ActivityArn)

		t.Cleanup(func() {
			_, _ = client.DeleteActivity(context.Background(), &sfn.DeleteActivityInput{ActivityArn: out.ActivityArn})
		})
	}

	list := func(t *testing.T, maxResults int32, token *string) ([]string, *string, error) {
		t.Helper()

		out, err := client.ListActivities(t.Context(), &sfn.ListActivitiesInput{MaxResults: maxResults, NextToken: token})
		if err != nil {
			return nil, nil, err
		}

		page := make([]string, 0, len(out.Activities))
		for _, activity := range out.Activities {
			page = append(page, aws.ToString(activity.Name))
		}

		return page, out.NextToken, nil
	}

	assertSFNListPaging(t, list, "test-paging-activity-")
	assertSFNTokenOutlivesItem(t, client, list, "test-paging-activity-c", arns[0])
}

// assertSFNTokenOutlivesItem deletes the activity a token was issued at and
// expects the next page to be the one that followed it.
func assertSFNTokenOutlivesItem(t *testing.T, client *sfn.Client, list sfnListFunc, name string, arn *string) {
	t.Helper()

	all := readSFNPages(t, list, 1)
	at := slices.Index(all, name)

	var token *string

	for range at + 1 {
		_, next, err := list(t, 1, token)
		if err != nil {
			t.Fatal(err)
		}

		token = next
	}

	_, err := client.DeleteActivity(t.Context(), &sfn.DeleteActivityInput{ActivityArn: arn})
	if err != nil {
		t.Fatal(err)
	}

	next, _, err := list(t, 1, token)
	if err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(next, ","); got != all[at+1] {
		t.Errorf("page after the deleted item = %q, want %q", got, all[at+1])
	}
}

func TestSFN_ListExecutionsPaging(t *testing.T) {
	client := newSFNClient(t)
	arn := createPagingStateMachine(t, client, uniquePagingName("test-paging-executions"),
		`{"StartAt":"Ok","States":{"Ok":{"Type":"Pass","End":true}}}`)

	for _, name := range []string{"first", "second", "third"} {
		startPagingExecution(t, client, arn, name, "{}")
	}

	list := func(status sfntypes.ExecutionStatus) sfnListFunc {
		return func(t *testing.T, maxResults int32, token *string) ([]string, *string, error) {
			t.Helper()

			out, err := client.ListExecutions(t.Context(), &sfn.ListExecutionsInput{
				StateMachineArn: aws.String(arn), StatusFilter: status, MaxResults: maxResults, NextToken: token,
			})
			if err != nil {
				return nil, nil, err
			}

			page := make([]string, 0, len(out.Executions))
			for _, execution := range out.Executions {
				page = append(page, aws.ToString(execution.Name))
			}

			return page, out.NextToken, nil
		}
	}

	all := list("")
	succeeded := list(sfntypes.ExecutionStatusSucceeded)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string][]string{
		"pagesOfOne":      readSFNPages(t, all, 1),
		"oneMoreThanPage": readSFNPages(t, all, 2),
		"exactPage":       readSFNPages(t, all, 3),
		"filtered":        readSFNPages(t, succeeded, 2),
	})

	_, token, err := all(t, 1, nil)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = succeeded(t, 1, token)
	assertAPIErrorCode(t, err, "InvalidToken")

	assertSFNListErrors(t, all)
}

func TestSFN_GetExecutionHistoryPaging(t *testing.T) {
	client := newSFNClient(t)
	arn := createPagingStateMachine(t, client, uniquePagingName("test-paging-history"),
		`{"StartAt":"Ok","States":{"Ok":{"Type":"Pass","End":true}}}`)
	execution := startPagingExecution(t, client, arn, "only", "{}")

	history := func(reverse bool) sfnListFunc {
		return func(t *testing.T, maxResults int32, token *string) ([]string, *string, error) {
			t.Helper()

			out, err := client.GetExecutionHistory(t.Context(), &sfn.GetExecutionHistoryInput{
				ExecutionArn: aws.String(execution), MaxResults: maxResults, NextToken: token, ReverseOrder: reverse,
			})
			if err != nil {
				return nil, nil, err
			}

			page := make([]string, 0, len(out.Events))
			for _, event := range out.Events {
				page = append(page, strconv.FormatInt(event.Id, 10))
			}

			return page, out.NextToken, nil
		}
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string][]string{
		"oneMoreThanPage": readSFNPages(t, history(false), 1),
		"exactPage":       readSFNPages(t, history(false), 2),
		"reversed":        readSFNPages(t, history(true), 1),
		"reversedExact":   readSFNPages(t, history(true), 2),
	})

	assertSFNListErrors(t, history(false))
}

func TestSFN_ListMapRunsPaging(t *testing.T) {
	const processor = `{"ProcessorConfig":{"Mode":"DISTRIBUTED","ExecutionType":"STANDARD"},` +
		`"StartAt":"Ok","States":{"Ok":{"Type":"Pass","End":true}}}`

	client := newSFNClient(t)
	arn := createPagingStateMachine(t, client, uniquePagingName("test-paging-map-runs"), fmt.Sprintf(`{"StartAt":"One","States":{
		"One":{"Type":"Map","ItemProcessor":%[1]s,"Next":"Two"},
		"Two":{"Type":"Map","ItemProcessor":%[1]s,"Next":"Three"},
		"Three":{"Type":"Map","ItemProcessor":%[1]s,"End":true}}}`, processor))
	execution := startPagingExecution(t, client, arn, "only", "[1]")

	list := func(t *testing.T, maxResults int32, token *string) ([]string, *string, error) {
		t.Helper()

		out, err := client.ListMapRuns(t.Context(), &sfn.ListMapRunsInput{
			ExecutionArn: aws.String(execution), MaxResults: maxResults, NextToken: token,
		})
		if err != nil {
			return nil, nil, err
		}

		page := make([]string, 0, len(out.MapRuns))
		for _, run := range out.MapRuns {
			page = append(page, aws.ToString(run.MapRunArn))
		}

		return page, out.NextToken, nil
	}

	all := readSFNPages(t, list, 0)
	pages := readSFNPages(t, list, 2)

	if got := strings.Join(pages, ","); got != strings.Join(all, ",") {
		t.Errorf("pages %v do not add up to %v", pages, all)
	}

	sizes := make([]int, 0, len(pages))
	for _, page := range pages {
		sizes = append(sizes, len(strings.Split(page, ",")))
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"pageSizes": sizes,
		"boundary":  sfnBoundaryOf(t, list),
	})

	assertSFNListErrors(t, list)
}

// assertSFNListPaging reads a list every test adds to: its own items, named by
// prefix, have to come once each and in the order they were created in.
func assertSFNListPaging(t *testing.T, list sfnListFunc, prefix string) {
	t.Helper()

	var own []string

	for _, name := range readSFNPages(t, list, 1) {
		if strings.HasPrefix(name, prefix) {
			own = append(own, name)
		}
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{"own": own, "boundary": sfnBoundaryOf(t, list)})

	assertSFNListErrors(t, list)
}

// readSFNPages follows the tokens to the end and returns each page.
func readSFNPages(t *testing.T, list sfnListFunc, maxResults int32) []string {
	t.Helper()

	var (
		pages []string
		token *string
	)

	for len(pages) < maxSFNPages {
		page, next, err := list(t, maxResults, token)
		if err != nil {
			t.Fatal(err)
		}

		pages = append(pages, strings.Join(page, ","))

		if next == nil {
			break
		}

		token = next
	}

	return pages
}

// sfnBoundaryOf reads the list in one page of exactly its size, and in one
// that is an item short.
func sfnBoundaryOf(t *testing.T, list sfnListFunc) sfnBoundary {
	t.Helper()

	read := func(maxResults int32, token *string) ([]string, *string) {
		t.Helper()

		page, next, err := list(t, maxResults, token)
		if err != nil {
			t.Fatal(err)
		}

		return page, next
	}

	full, _ := read(1000, nil)
	total := int32(len(full))
	exact, exactNext := read(total, nil)
	short, shortNext := read(total-1, nil)
	rest, _ := read(total-1, shortNext)

	if !slices.Equal(exact, slices.Concat(short, rest)) {
		t.Errorf("pages %v + %v do not add up to %v", short, rest, exact)
	}

	return sfnBoundary{ExactPageHasNext: exactNext != nil, ShortPageHasNext: shortNext != nil, Rest: len(rest)}
}

// assertSFNListErrors checks what every list refuses.
func assertSFNListErrors(t *testing.T, list sfnListFunc) {
	t.Helper()

	_, _, err := list(t, 1001, nil)
	assertAPIErrorCode(t, err, "ValidationException")

	_, _, err = list(t, 1, aws.String("not-a-token"))
	assertAPIErrorCode(t, err, "InvalidToken")
}

func createPagingStateMachine(t *testing.T, client *sfn.Client, name, definition string) string {
	t.Helper()

	out, err := client.CreateStateMachine(t.Context(), &sfn.CreateStateMachineInput{
		Name: aws.String(name), Definition: aws.String(definition), RoleArn: aws.String(sfnPagingRole),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteStateMachine(context.Background(), &sfn.DeleteStateMachineInput{
			StateMachineArn: out.StateMachineArn,
		})
	})

	return aws.ToString(out.StateMachineArn)
}

// uniquePagingName keeps a second run on the same server from colliding with
// the executions of the first, which outlive their state machine.
func uniquePagingName(prefix string) string {
	return prefix + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
}

// startPagingExecution starts an execution and waits for it to succeed.
func startPagingExecution(t *testing.T, client *sfn.Client, stateMachine, name, input string) string {
	t.Helper()

	out, err := client.StartExecution(t.Context(), &sfn.StartExecutionInput{
		StateMachineArn: aws.String(stateMachine), Name: aws.String(name), Input: aws.String(input),
	})
	if err != nil {
		t.Fatal(err)
	}

	arn := aws.ToString(out.ExecutionArn)
	if got := waitForSFNExecutionTerminal(t, client, arn); got.Status != sfntypes.ExecutionStatusSucceeded {
		t.Fatalf("execution %s: status %s: %s", name, got.Status, aws.ToString(got.Cause))
	}

	return arn
}
