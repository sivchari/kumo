package cligen

import (
	"context"
	"errors"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/kinesis"
	kinesisTypes "github.com/aws/aws-sdk-go-v2/service/kinesis/types"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	"github.com/aws/aws-sdk-go-v2/service/ram"
	"github.com/aws/aws-sdk-go-v2/service/route53"
)

// A name that the SDK does not have would only show when the command runs, or
// not at all: an unknown operation prints its first page.
func TestPaginations_MembersExist(t *testing.T) {
	t.Parallel()

	// The clients of the hand-written commands that cli-gen has no binding for.
	clients := []reflect.Type{
		reflect.TypeFor[cloudfront.Client](),
		reflect.TypeFor[lambda.Client](),
		reflect.TypeFor[ram.Client](),
		reflect.TypeFor[route53.Client](),
	}
	for binding := range maps.Values(sdkBindings) {
		clients = append(clients, binding.ClientType)
	}

	all, err := paginations()
	if err != nil {
		t.Fatal(err)
	}

	for name, p := range all {
		pkg, operation, _ := strings.Cut(name, ".")

		i := slices.IndexFunc(clients, func(c reflect.Type) bool { return path.Base(c.PkgPath()) == pkg })
		if i < 0 {
			t.Errorf("%s: no client", name)

			continue
		}

		method, ok := reflect.PointerTo(clients[i]).MethodByName(operation)
		if !ok {
			t.Errorf("%s: no operation", name)

			continue
		}

		input := method.Type.In(2).Elem()
		if found, err := paginationOf(input); err != nil || found != p {
			t.Errorf("%s: not found by %s", name, input)
		}

		checkPagination(t, input, method.Type.Out(0).Elem(), p)
	}
}

// checkPagination reports the members of p that input and output do not have,
// or have with a type that cannot be paged.
func checkPagination(t *testing.T, input, output reflect.Type, p *pagination) {
	t.Helper()

	check := func(of reflect.Type, fits func(reflect.Type) bool, paths ...string) {
		for _, path := range paths {
			if got, ok := memberType(of, path); path != "" && (!ok || !fits(got)) {
				t.Errorf("%s has no usable %s", of, path)
			}
		}
	}

	anyType := func(reflect.Type) bool { return true }
	check(input, anyType, p.Limit)
	check(output, func(r reflect.Type) bool { return r.Kind() == reflect.Slice || r.Kind() == reflect.Int32 }, p.Results...)
	check(output, anyType, p.Keep...)
	check(output, func(r reflect.Type) bool { return r == reflect.TypeFor[bool]() || r == reflect.TypeFor[*bool]() }, p.More)

	out := p.Out
	if out == nil {
		out = p.In
	}

	if len(out) != len(p.In) {
		t.Fatalf("%s: %d tokens in, %d out", input, len(p.In), len(out))
	}

	for i, name := range p.In {
		to, okTo := memberType(input, name)
		from, okFrom := memberType(output, out[i])

		if !okTo || !okFrom || !from.AssignableTo(to) {
			t.Errorf("%s: %s cannot take %s", input, name, out[i])
		}
	}
}

func memberType(t reflect.Type, path string) (reflect.Type, bool) {
	for name := range strings.SplitSeq(path, ".") {
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}

		name, last := strings.CutSuffix(name, "[-1]")

		field, ok := t.FieldByName(name)
		if !ok {
			return nil, false
		}

		t = field.Type
		if last {
			t = t.Elem()
		}
	}

	return t, true
}

// The token of DescribeStream is inside its last shard.
func TestPaginate_DescribeStream(t *testing.T) {
	t.Parallel()

	const first, second, third = "shard-1", "shard-2", "shard-3"

	var after []string

	call := func(_ context.Context, in *kinesis.DescribeStreamInput, _ ...func(*kinesis.Options)) (*kinesis.DescribeStreamOutput, error) {
		after = append(after, aws.ToString(in.ExclusiveStartShardId))

		name, ids, more := "first-page", []string{first, second}, true
		if len(after) > 1 {
			name, ids, more = "second-page", []string{third}, false
		}

		description := &kinesisTypes.StreamDescription{StreamName: aws.String(name), HasMoreShards: aws.Bool(more)}
		for _, id := range ids {
			description.Shards = append(description.Shards, kinesisTypes.Shard{ShardId: aws.String(id)})
		}

		return &kinesis.DescribeStreamOutput{StreamDescription: description}, nil
	}

	out, err := Paginate(t.Context(), call, &kinesis.DescribeStreamInput{}, false)
	if err != nil {
		t.Fatal(err)
	}

	shards := make([]string, 0, len(out.StreamDescription.Shards))
	for _, s := range out.StreamDescription.Shards {
		shards = append(shards, aws.ToString(s.ShardId))
	}

	if !slices.Equal(after, []string{"", second}) || !slices.Equal(shards, []string{first, second, third}) {
		t.Errorf("asked after %q and got %q", after, shards)
	}

	if name := aws.ToString(out.StreamDescription.StreamName); name != "first-page" {
		t.Errorf("StreamName is %q, want the one of the first page", name)
	}
}

func TestPaginate_RepeatedToken(t *testing.T) {
	t.Parallel()

	calls := 0
	call := func(context.Context, *dynamodb.ListTablesInput, ...func(*dynamodb.Options)) (*dynamodb.ListTablesOutput, error) {
		calls++
		if calls > 2 {
			t.Fatal("the same token was followed again")
		}

		return &dynamodb.ListTablesOutput{LastEvaluatedTableName: aws.String("a")}, nil
	}

	if _, err := Paginate(t.Context(), call, &dynamodb.ListTablesInput{}, false); !errors.Is(err, errRepeatedToken) {
		t.Errorf("err is %v, want %v", err, errRepeatedToken)
	}
}
