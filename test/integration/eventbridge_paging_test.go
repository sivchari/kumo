//go:build integration

package integration

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge"
	"github.com/aws/aws-sdk-go-v2/service/eventbridge/types"
	"github.com/sivchari/golden"
)

// maxEBPages bounds a pagination loop, so that a token which never ends it
// fails the test instead of hanging it.
const maxEBPages = 50

// ebListFunc reads one page of a list.
type ebListFunc func(t *testing.T, limit *int32, token *string) ([]string, *string, error)

func TestEventBridge_ListEventBusesPaging(t *testing.T) {
	client := newEventBridgeClient(t)

	for _, name := range []string{"test-paging-bus-c", "test-paging-bus-a", "test-paging-bus-d"} {
		createPagingBus(t, client, name)
	}

	list := func(prefix string) ebListFunc {
		return func(t *testing.T, limit *int32, token *string) ([]string, *string, error) {
			t.Helper()

			out, err := client.ListEventBuses(t.Context(), &eventbridge.ListEventBusesInput{
				NamePrefix: aws.String(prefix), Limit: limit, NextToken: token,
			})
			if err != nil {
				return nil, nil, err
			}

			page := make([]string, 0, len(out.EventBuses))
			for _, bus := range out.EventBuses {
				page = append(page, aws.ToString(bus.Name))
			}

			return page, out.NextToken, nil
		}
	}

	all := list("test-paging-bus-")

	assertEBListPaging(t, all, func() { createPagingBus(t, client, "test-paging-bus-b") })

	_, token, err := all(t, aws.Int32(1), nil)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = list("test-paging-")(t, aws.Int32(1), token)
	assertAPIErrorCode(t, err, "InvalidToken")
}

func TestEventBridge_ListRulesPaging(t *testing.T) {
	client := newEventBridgeClient(t)
	bus, other := "test-paging-rules", "test-paging-rules-other"
	createPagingBus(t, client, bus)
	createPagingBus(t, client, other)

	for _, name := range []string{"rule-c", "rule-a", "rule-d"} {
		putPagingRule(t, client, bus, name)
	}

	list := func(busName string) ebListFunc {
		return func(t *testing.T, limit *int32, token *string) ([]string, *string, error) {
			t.Helper()

			out, err := client.ListRules(t.Context(), &eventbridge.ListRulesInput{
				EventBusName: aws.String(busName), Limit: limit, NextToken: token,
			})
			if err != nil {
				return nil, nil, err
			}

			page := make([]string, 0, len(out.Rules))
			for _, rule := range out.Rules {
				page = append(page, aws.ToString(rule.Name))
			}

			return page, out.NextToken, nil
		}
	}

	assertEBListPaging(t, list(bus), func() { putPagingRule(t, client, bus, "rule-b") })

	_, token, err := list(bus)(t, aws.Int32(1), nil)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = list(other)(t, aws.Int32(1), token)
	assertAPIErrorCode(t, err, "InvalidToken")

	// More rules than the page size kumo used to default to.
	for i := range 8 {
		putPagingRule(t, client, bus, fmt.Sprintf("rule-e%d", i))
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name()+"_default", readEBPages(t, list(bus), nil))
}

func TestEventBridge_ListTargetsByRulePaging(t *testing.T) {
	client := newEventBridgeClient(t)
	bus := "test-paging-targets"
	createPagingBus(t, client, bus)
	putPagingRule(t, client, bus, "rule")
	putPagingRule(t, client, bus, "other")

	for _, id := range []string{"target-c", "target-a", "target-d"} {
		putPagingTarget(t, client, bus, "rule", id)
	}

	list := func(rule string) ebListFunc {
		return func(t *testing.T, limit *int32, token *string) ([]string, *string, error) {
			t.Helper()

			out, err := client.ListTargetsByRule(t.Context(), &eventbridge.ListTargetsByRuleInput{
				EventBusName: aws.String(bus), Rule: aws.String(rule), Limit: limit, NextToken: token,
			})
			if err != nil {
				return nil, nil, err
			}

			page := make([]string, 0, len(out.Targets))
			for _, target := range out.Targets {
				page = append(page, aws.ToString(target.Id))
			}

			return page, out.NextToken, nil
		}
	}

	assertEBListPaging(t, list("rule"), func() { putPagingTarget(t, client, bus, "rule", "target-b") })

	_, token, err := list("rule")(t, aws.Int32(2), nil)
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = list("other")(t, aws.Int32(1), token)
	assertAPIErrorCode(t, err, "InvalidToken")

	// The target the token was issued at is gone by the time it is used.
	removePagingTargets(t, client, bus, "rule", "target-b")

	next, _, err := list("rule")(t, aws.Int32(2), token)
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_removed", strings.Join(next, ","))
}

// assertEBListPaging reads a list of three items around its page boundary, then
// once more with add called after its first page.
func assertEBListPaging(t *testing.T, list ebListFunc, add func()) {
	t.Helper()

	readings := map[string][]string{
		"pagesOfOne":      readEBPages(t, list, aws.Int32(1)),
		"oneMoreThanPage": readEBPages(t, list, aws.Int32(2)),
		"exactPage":       readEBPages(t, list, aws.Int32(3)),
		"largestLimit":    readEBPages(t, list, aws.Int32(100)),
	}

	first, token, err := list(t, aws.Int32(2), nil)
	if err != nil {
		t.Fatal(err)
	}

	add()

	rest, _, err := list(t, nil, token)
	if err != nil {
		t.Fatal(err)
	}

	readings["addedBetweenPages"] = []string{strings.Join(first, ","), strings.Join(rest, ",")}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), readings)

	for _, limit := range []int32{0, 101} {
		_, _, err = list(t, aws.Int32(limit), nil)
		assertAPIErrorCode(t, err, "ValidationException")
	}

	_, _, err = list(t, nil, aws.String("not-a-token"))
	assertAPIErrorCode(t, err, "InvalidToken")
}

// readEBPages follows the tokens to the end and returns each page.
func readEBPages(t *testing.T, list ebListFunc, limit *int32) []string {
	t.Helper()

	var (
		pages []string
		token *string
	)

	for len(pages) < maxEBPages {
		page, next, err := list(t, limit, token)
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

func createPagingBus(t *testing.T, client *eventbridge.Client, name string) {
	t.Helper()

	_, err := client.CreateEventBus(t.Context(), &eventbridge.CreateEventBusInput{Name: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteEventBus(context.Background(), &eventbridge.DeleteEventBusInput{Name: aws.String(name)})
	})
}

func putPagingRule(t *testing.T, client *eventbridge.Client, bus, name string) {
	t.Helper()

	_, err := client.PutRule(t.Context(), &eventbridge.PutRuleInput{
		EventBusName: aws.String(bus), Name: aws.String(name), EventPattern: aws.String(`{"source":["paging"]}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRule(context.Background(), &eventbridge.DeleteRuleInput{
			EventBusName: aws.String(bus), Name: aws.String(name), Force: true,
		})
	})
}

func putPagingTarget(t *testing.T, client *eventbridge.Client, bus, rule, id string) {
	t.Helper()

	_, err := client.PutTargets(t.Context(), &eventbridge.PutTargetsInput{
		EventBusName: aws.String(bus), Rule: aws.String(rule),
		Targets: []types.Target{{Id: aws.String(id), Arn: aws.String("arn:aws:sqs:us-east-1:000000000000:paging")}},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { removePagingTargets(t, client, bus, rule, id) })
}

func removePagingTargets(t *testing.T, client *eventbridge.Client, bus, rule string, ids ...string) {
	t.Helper()

	_, _ = client.RemoveTargets(context.Background(), &eventbridge.RemoveTargetsInput{
		EventBusName: aws.String(bus), Rule: aws.String(rule), Ids: ids,
	})
}
