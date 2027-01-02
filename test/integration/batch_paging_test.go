//go:build integration

package integration

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/batch"
	"github.com/aws/aws-sdk-go-v2/service/batch/types"
	"github.com/sivchari/golden"
)

// batchList is one of the Describe operations that pages through resources.
type batchList struct {
	// describe returns the names of a page and the ARNs of the same items.
	describe func(filter []string, size *int32, token *string) (names, arns []string, next *string, err error)
	remove   func(name string) error
}

// walk returns the suffixes of the names prefixed with prefix in every page,
// following the tokens of pages of size 1.
func (l batchList) walk(t *testing.T, prefix string) []string {
	t.Helper()

	var (
		listed []string
		token  *string
	)

	for {
		names, _, next, err := l.describe(nil, aws.Int32(1), token)
		if err != nil {
			t.Fatal(err)
		}

		listed = append(listed, ownSuffixes(prefix, names)...)

		if next == nil {
			return listed
		}

		// The same token again would ask for the same page for ever.
		if aws.ToString(next) == aws.ToString(token) {
			t.Fatalf("the token did not advance past %v", names)
		}

		token = next
	}
}

// pages pages through list, which holds prefix+"a", "b" and "c", and returns
// what each request answered. It deletes prefix+"b".
func (l batchList) pages(t *testing.T, prefix string) map[string]any {
	t.Helper()

	record := map[string]any{"unfilteredByOne": l.walk(t, prefix)}
	page := func(step string, filter []string, size *int32, token *string) ([]string, *string) {
		names, arns, next, err := l.describe(filter, size, token)
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}

		record[step] = []any{ownSuffixes(prefix, names), next != nil}

		return arns, next
	}
	refuse := func(step string, filter []string, size *int32, token *string) {
		_, _, _, err := l.describe(filter, size, token)
		record[step] = refusalFrom(t, err)
	}

	filter := []string{prefix + "c", prefix + "a", prefix + "a", prefix + "b"}

	arns, _ := page("all", filter, nil, nil)
	page("hundred", filter, aws.Int32(100), nil)
	_, token := page("first", filter, aws.Int32(2), nil)
	// The same names in another order, one of them as an ARN, are the same filter.
	page("rest", []string{arns[0], prefix + "b", prefix + "c"}, aws.Int32(2), token)
	refuse("otherFilter", filter[:2], nil, token)
	refuse("noFilter", nil, nil, token)
	refuse("zero", nil, aws.Int32(0), nil)
	refuse("tooMany", nil, aws.Int32(101), nil)
	refuse("madeUpToken", nil, nil, aws.String("made-up"))

	// The token outlives the resource it names.
	_, token = page("beforeDelete", filter, aws.Int32(1), nil)
	if err := l.remove(prefix + "b"); err != nil {
		t.Fatal(err)
	}

	page("afterDelete", filter, aws.Int32(1), token)

	return record
}

func ownSuffixes(prefix string, names []string) []string {
	suffixes := []string{}

	for _, name := range names {
		if suffix, ok := strings.CutPrefix(name, prefix); ok {
			suffixes = append(suffixes, suffix)
		}
	}

	return suffixes
}

func TestBatch_DescribePaging(t *testing.T) {
	t.Parallel()

	client := createBatchClient(t)
	prefix := uniqueName("batch-paging") + "-"

	var environmentARN *string

	for _, suffix := range []string{"c", "a", "b"} {
		environmentARN = createBatchEnvironment(t, client, unmanagedBatchEnvironment(prefix+suffix)).ComputeEnvironmentArn
	}

	for _, suffix := range []string{"c", "a", "b"} {
		createBatchQueue(t, client, &batch.CreateJobQueueInput{
			JobQueueName: aws.String(prefix + suffix),
			Priority:     aws.Int32(1),
			ComputeEnvironmentOrder: []types.ComputeEnvironmentOrder{
				{ComputeEnvironment: environmentARN, Order: aws.Int32(1)},
			},
		})
	}

	environments := batchList{
		describe: func(filter []string, size *int32, token *string) (names, arns []string, next *string, err error) {
			out, err := client.DescribeComputeEnvironments(t.Context(), &batch.DescribeComputeEnvironmentsInput{
				ComputeEnvironments: filter, MaxResults: size, NextToken: token,
			})
			if err != nil {
				return nil, nil, nil, err
			}

			for i := range out.ComputeEnvironments {
				names = append(names, aws.ToString(out.ComputeEnvironments[i].ComputeEnvironmentName))
				arns = append(arns, aws.ToString(out.ComputeEnvironments[i].ComputeEnvironmentArn))
			}

			return names, arns, out.NextToken, nil
		},
		remove: func(name string) error {
			_, err := client.DeleteComputeEnvironment(t.Context(), &batch.DeleteComputeEnvironmentInput{
				ComputeEnvironment: aws.String(name),
			})

			return err
		},
	}
	queues := batchList{
		describe: func(filter []string, size *int32, token *string) (names, arns []string, next *string, err error) {
			out, err := client.DescribeJobQueues(t.Context(), &batch.DescribeJobQueuesInput{
				JobQueues: filter, MaxResults: size, NextToken: token,
			})
			if err != nil {
				return nil, nil, nil, err
			}

			for i := range out.JobQueues {
				names = append(names, aws.ToString(out.JobQueues[i].JobQueueName))
				arns = append(arns, aws.ToString(out.JobQueues[i].JobQueueArn))
			}

			return names, arns, out.NextToken, nil
		},
		remove: func(name string) error {
			_, err := client.DeleteJobQueue(t.Context(), &batch.DeleteJobQueueInput{JobQueue: aws.String(name)})

			return err
		},
	}

	// A token of one list is not one of the other.
	_, _, token, err := environments.describe(nil, aws.Int32(1), nil)
	if err != nil {
		t.Fatal(err)
	}

	_, _, _, err = queues.describe(nil, nil, token)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"otherList":           refusalFrom(t, err),
		"computeEnvironments": environments.pages(t, prefix),
		"jobQueues":           queues.pages(t, prefix),
	})
}
