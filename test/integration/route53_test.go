//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/aws/smithy-go"
	"github.com/sivchari/golden"
)

// The API reference limits HostedZone.Id and ChangeInfo.Id to 32 characters
// after the path prefix.
var (
	route53ZoneIDPattern   = regexp.MustCompile(`^/hostedzone/[A-Z0-9]{1,32}$`)
	route53ChangeIDPattern = regexp.MustCompile(`^/change/[A-Z0-9]{1,32}$`)
)

func newRoute53Client(t *testing.T) *route53.Client {
	t.Helper()

	return route53.NewFromConfig(awsConfig(t), func(o *route53.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// route53Refusal is what a refused Route 53 call answered.
type route53Refusal struct {
	Status int
	Code   string
}

func route53RefusalOf(t *testing.T, err error) route53Refusal {
	t.Helper()

	var (
		apiErr  smithy.APIError
		respErr *awshttp.ResponseError
	)

	if !errors.As(err, &apiErr) || !errors.As(err, &respErr) {
		return route53Refusal{Code: fmt.Sprint(err)}
	}

	return route53Refusal{Status: respErr.HTTPStatusCode(), Code: apiErr.ErrorCode()}
}

// deleteZoneOnCleanup deletes the hosted zone, and the record sets the test
// left in it, when the test ends.
func deleteZoneOnCleanup(t *testing.T, client *route53.Client, id string) {
	t.Helper()

	t.Cleanup(func() {
		ctx := context.Background()

		listed, err := client.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{HostedZoneId: aws.String(id)})
		if err == nil {
			if changes := deletionsOf(listed.ResourceRecordSets); len(changes) > 0 {
				_ = changeRecordSets(ctx, client, id, changes...)
			}
		}

		_, _ = client.DeleteHostedZone(ctx, &route53.DeleteHostedZoneInput{Id: aws.String(id)})
	})
}

// deletionsOf returns a deletion of every record set but the zone's own NS and
// SOA records, which cannot be deleted.
func deletionsOf(sets []types.ResourceRecordSet) []types.Change {
	var apex string

	for _, set := range sets {
		if set.Type == types.RRTypeSoa {
			apex = aws.ToString(set.Name)
		}
	}

	var changes []types.Change

	for i := range sets {
		own := aws.ToString(sets[i].Name) == apex && (sets[i].Type == types.RRTypeNs || sets[i].Type == types.RRTypeSoa)
		if !own {
			changes = append(changes, types.Change{Action: types.ChangeActionDelete, ResourceRecordSet: &sets[i]})
		}
	}

	return changes
}

// createZone creates a hosted zone, private when vpc is given, and returns its
// ID. The zone is deleted when the test ends.
func createZone(t *testing.T, client *route53.Client, name string, vpc *types.VPC) string {
	t.Helper()

	created, err := client.CreateHostedZone(t.Context(), &route53.CreateHostedZoneInput{
		Name: aws.String(name), CallerReference: aws.String(uniqueName(name)), VPC: vpc,
	})
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(created.HostedZone.Id)
	deleteZoneOnCleanup(t, client, id)

	return id
}

// bareZoneID is the form of a hosted zone ID that tags, markers and tokens
// take.
func bareZoneID(id string) string {
	return strings.TrimPrefix(id, "/hostedzone/")
}

func TestRoute53_HostedZoneLifecycle(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()
	reference := uniqueName("r53-lifecycle")

	// The name is stored in lower case and fully qualified.
	created, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:             aws.String("R53-Lifecycle.Example"),
		CallerReference:  aws.String(reference),
		HostedZoneConfig: &types.HostedZoneConfig{Comment: aws.String("first")},
	})
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(created.HostedZone.Id)
	deleteZoneOnCleanup(t, client, id)

	changeID := aws.ToString(created.ChangeInfo.Id)
	if !route53ZoneIDPattern.MatchString(id) || !route53ChangeIDPattern.MatchString(changeID) {
		t.Errorf("IDs = %q and %q", id, changeID)
	}

	// Location names the zone on the server that was asked.
	if got, want := aws.ToString(created.Location), testEndpoint()+"/2013-04-01"+id; got != want {
		t.Errorf("Location = %q, want %q", got, want)
	}

	got, err := client.GetHostedZone(ctx, &route53.GetHostedZoneInput{Id: aws.String(id)})
	if err != nil {
		t.Fatal(err)
	}

	if ref := aws.ToString(got.HostedZone.CallerReference); ref != reference {
		t.Errorf("CallerReference = %q, want %q", ref, reference)
	}

	change, err := client.GetChange(ctx, &route53.GetChangeInput{Id: aws.String(changeID)})
	if err != nil {
		t.Fatal(err)
	}

	if age := time.Since(aws.ToTime(change.ChangeInfo.SubmittedAt)); age.Abs() > 10*time.Minute {
		t.Errorf("SubmittedAt = %v, %v ago", change.ChangeInfo.SubmittedAt, age)
	}

	golden.New(t, golden.WithIgnoreFields("Id", "CallerReference", "SubmittedAt", "Location", "ResultMetadata")).
		Assert(t.Name(), map[string]any{"create": created, "get": got, "change": change})

	www := aRecordChange(types.ChangeActionCreate, "www.r53-lifecycle.example", 300, "192.0.2.1")
	if err := changeRecordSets(ctx, client, id, www); err != nil {
		t.Fatal(err)
	}

	_, notEmpty := client.DeleteHostedZone(ctx, &route53.DeleteHostedZoneInput{Id: aws.String(id)})

	www.Action = types.ChangeActionDelete
	if err := changeRecordSets(ctx, client, id, www); err != nil {
		t.Fatal(err)
	}

	deleted, err := client.DeleteHostedZone(ctx, &route53.DeleteHostedZoneInput{Id: aws.String(id)})
	if err != nil {
		t.Fatal(err)
	}

	if deletedID := aws.ToString(deleted.ChangeInfo.Id); !route53ChangeIDPattern.MatchString(deletedID) {
		t.Errorf("DeleteHostedZone change ID = %q", deletedID)
	}

	_, getGone := client.GetHostedZone(ctx, &route53.GetHostedZoneInput{Id: aws.String(id)})
	_, deleteGone := client.DeleteHostedZone(ctx, &route53.DeleteHostedZoneInput{Id: aws.String(id)})
	_, unknownChange := client.GetChange(ctx, &route53.GetChangeInput{Id: aws.String("CUNKNOWN")})

	golden.New(t).Assert(t.Name()+"_refusals", map[string]route53Refusal{
		"delete_not_empty": route53RefusalOf(t, notEmpty),
		"get_deleted":      route53RefusalOf(t, getGone),
		"delete_deleted":   route53RefusalOf(t, deleteGone),
		"unknown_change":   route53RefusalOf(t, unknownChange),
	})
}

func TestRoute53_CreateHostedZoneRefusals(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)

	refusal := func(name, reference, delegationSet string) route53Refusal {
		input := &route53.CreateHostedZoneInput{Name: aws.String(name), CallerReference: aws.String(reference)}
		if delegationSet != "" {
			input.DelegationSetId = aws.String(delegationSet)
		}

		out, err := client.CreateHostedZone(t.Context(), input)
		if err == nil {
			deleteZoneOnCleanup(t, client, aws.ToString(out.HostedZone.Id))
		}

		return route53RefusalOf(t, err)
	}

	golden.New(t).Assert(t.Name(), map[string]route53Refusal{
		"no_name":             refusal("", uniqueName("r53-refused"), ""),
		"no_reference":        refusal("r53-refused.example", "", ""),
		"delegation_set":      refusal("r53-refused.example", uniqueName("r53-refused"), "N1PA6795SAMPLE"),
		"long_delegation_set": refusal("r53-refused.example", uniqueName("r53-refused"), strings.Repeat("N", 33)),
	})
}

func TestRoute53_HostedZoneTags(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()
	// The SDK does not take the path prefix off a tagged resource's ID.
	id := aws.String(bareZoneID(createZone(t, client, "r53-tags.example", nil)))

	tag := func(key, value string) types.Tag {
		return types.Tag{Key: aws.String(key), Value: aws.String(value)}
	}
	changeAndList := func(add []types.Tag, remove []string) *types.ResourceTagSet {
		if _, err := client.ChangeTagsForResource(ctx, &route53.ChangeTagsForResourceInput{
			ResourceType: types.TagResourceTypeHostedzone, ResourceId: id, AddTags: add, RemoveTagKeys: remove,
		}); err != nil {
			t.Fatal(err)
		}

		out, err := client.ListTagsForResource(ctx, &route53.ListTagsForResourceInput{
			ResourceType: types.TagResourceTypeHostedzone, ResourceId: id,
		})
		if err != nil {
			t.Fatal(err)
		}

		if got := aws.ToString(out.ResourceTagSet.ResourceId); got != aws.ToString(id) {
			t.Errorf("ResourceId = %q, want %q", got, aws.ToString(id))
		}

		return out.ResourceTagSet
	}

	added := changeAndList([]types.Tag{tag("Environment", "test"), tag("Project", "kumo")}, nil)
	// A key that is there already takes the new value, and the others stay.
	updated := changeAndList([]types.Tag{tag("Project", "emulator"), tag("Team", "dns")}, nil)
	removed := changeAndList(nil, []string{"Environment"})

	golden.New(t, golden.WithIgnoreFields("ResourceId")).Assert(t.Name(), map[string]any{
		"added": added, "updated": updated, "removed": removed,
	})
}

// The Terraform AWS provider calls UpdateHostedZoneComment when a comment
// changes, with an empty one when it is removed. A private zone stays private.
func TestRoute53_UpdateHostedZoneComment(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()
	id := createZone(t, client, "r53-comment.example", testVPC("vpc-r53-comment"))

	update := func(comment string) map[string]*types.HostedZoneConfig {
		out, err := client.UpdateHostedZoneComment(ctx, &route53.UpdateHostedZoneCommentInput{
			Id: aws.String(id), Comment: aws.String(comment),
		})
		if err != nil {
			t.Fatal(err)
		}

		got, err := client.GetHostedZone(ctx, &route53.GetHostedZoneInput{Id: aws.String(id)})
		if err != nil {
			t.Fatal(err)
		}

		return map[string]*types.HostedZoneConfig{"response": out.HostedZone.Config, "read_back": got.HostedZone.Config}
	}

	// The limit of 256 counts characters, not bytes.
	longest, replaced, removed := update(strings.Repeat("é", 256)), update("after"), update("")

	_, tooLong := client.UpdateHostedZoneComment(ctx, &route53.UpdateHostedZoneCommentInput{
		Id: aws.String(id), Comment: aws.String(strings.Repeat("c", 257)),
	})
	_, unknown := client.UpdateHostedZoneComment(ctx, &route53.UpdateHostedZoneCommentInput{Id: aws.String("ZZZMISSING")})

	golden.New(t).Assert(t.Name(), map[string]any{
		"longest":          longest,
		"replaced":         replaced,
		"removed":          removed,
		"refusal_too_long": route53RefusalOf(t, tooLong),
		"refusal_unknown":  route53RefusalOf(t, unknown),
	})
}
