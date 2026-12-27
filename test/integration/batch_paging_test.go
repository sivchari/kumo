//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/batch"
	"github.com/aws/aws-sdk-go-v2/service/batch/types"
	"github.com/sivchari/golden"
)

// batchPage is one page of a Describe operation, reduced to the suffixes of the names created by the test.
type batchPage struct {
	Names     []string
	nextToken *string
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

// assertBatchPaging compares the pages of describe, both unfiltered and filtered by name.
// Other tests own resources too, so only the ones prefixed here are compared.
func assertBatchPaging(t *testing.T, prefix string, describe func(*batch.Client, []string, *int32, *string) (batchPage, error)) {
	t.Helper()

	client := createBatchClient(t)

	var (
		listed []string
		token  *string
	)

	for {
		page, err := describe(client, nil, aws.Int32(1), token)
		if err != nil {
			t.Fatal(err)
		}

		listed = append(listed, ownSuffixes(prefix, page.Names)...)

		if token = page.nextToken; token == nil {
			break
		}
	}

	ordered := golden.New(t, golden.WithIgnoreOrder(false))
	ordered.Assert(t.Name()+"_unfiltered", listed)

	filter := []string{prefix + "c", prefix + "a", prefix + "b"}

	first, err := describe(client, filter, aws.Int32(2), nil)
	if err != nil {
		t.Fatal(err)
	}

	ordered.Assert(t.Name()+"_first", ownSuffixes(prefix, first.Names))

	rest, err := describe(client, filter, aws.Int32(2), first.nextToken)
	if err != nil {
		t.Fatal(err)
	}

	ordered.Assert(t.Name()+"_rest", ownSuffixes(prefix, rest.Names))

	_, err = describe(client, nil, aws.Int32(101), nil)
	golden.New(t).Assert(t.Name()+"_maxResults", pageSizeRefusalOf(t, err))

	_, err = describe(client, filter[:2], nil, first.nextToken)
	golden.New(t).Assert(t.Name()+"_foreignToken", pageSizeRefusalOf(t, err))
}

func createBatchPagingComputeEnvironment(t *testing.T, client *batch.Client, name string) string {
	t.Helper()

	out, err := client.CreateComputeEnvironment(t.Context(), &batch.CreateComputeEnvironmentInput{
		ComputeEnvironmentName: aws.String(name),
		Type:                   types.CETypeManaged,
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteComputeEnvironment(context.Background(), &batch.DeleteComputeEnvironmentInput{
			ComputeEnvironment: aws.String(name),
		})
	})

	return aws.ToString(out.ComputeEnvironmentArn)
}

func TestBatch_DescribeComputeEnvironmentsPaging(t *testing.T) {
	client := createBatchClient(t)
	prefix := uniqueName("paging") + "-"

	for _, suffix := range []string{"c", "a", "b"} {
		createBatchPagingComputeEnvironment(t, client, prefix+suffix)
	}

	assertBatchPaging(t, prefix, func(client *batch.Client, filter []string, size *int32, token *string) (batchPage, error) {
		out, err := client.DescribeComputeEnvironments(t.Context(), &batch.DescribeComputeEnvironmentsInput{
			ComputeEnvironments: filter,
			MaxResults:          size,
			NextToken:           token,
		})
		if err != nil {
			return batchPage{}, err
		}

		page := batchPage{nextToken: out.NextToken}
		for i := range out.ComputeEnvironments {
			page.Names = append(page.Names, aws.ToString(out.ComputeEnvironments[i].ComputeEnvironmentName))
		}

		return page, nil
	})
}

func TestBatch_DescribeJobQueuesPaging(t *testing.T) {
	client := createBatchClient(t)
	prefix := uniqueName("paging") + "-"
	environment := createBatchPagingComputeEnvironment(t, client, prefix+"environment")

	for _, suffix := range []string{"c", "a", "b"} {
		name := aws.String(prefix + suffix)

		if _, err := client.CreateJobQueue(t.Context(), &batch.CreateJobQueueInput{
			JobQueueName: name,
			Priority:     aws.Int32(1),
			ComputeEnvironmentOrder: []types.ComputeEnvironmentOrder{
				{ComputeEnvironment: aws.String(environment), Order: aws.Int32(1)},
			},
		}); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, _ = client.DeleteJobQueue(context.Background(), &batch.DeleteJobQueueInput{JobQueue: name})
		})
	}

	assertBatchPaging(t, prefix, func(client *batch.Client, filter []string, size *int32, token *string) (batchPage, error) {
		out, err := client.DescribeJobQueues(t.Context(), &batch.DescribeJobQueuesInput{
			JobQueues:  filter,
			MaxResults: size,
			NextToken:  token,
		})
		if err != nil {
			return batchPage{}, err
		}

		page := batchPage{nextToken: out.NextToken}
		for i := range out.JobQueues {
			page.Names = append(page.Names, aws.ToString(out.JobQueues[i].JobQueueName))
		}

		return page, nil
	})
}
