//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/aws/aws-sdk-go-v2/service/route53/types"
	"github.com/sivchari/golden"
)

// maxRoute53IDLength is the length limit the Route 53 API reference sets for
// HostedZone.Id and ChangeInfo.Id, measured without the path prefix.
const maxRoute53IDLength = 32

// route53IDPattern matches the characters Route 53 uses in IDs.
var route53IDPattern = regexp.MustCompile(`^[A-Z0-9]+$`)

func newRoute53Client(t *testing.T) *route53.Client {
	t.Helper()

	return route53.NewFromConfig(awsConfig(t), func(o *route53.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

func TestRoute53_CreateHostedZone(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	result, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("example.com"),
		CallerReference: aws.String("test-create-hosted-zone"),
		HostedZoneConfig: &types.HostedZoneConfig{
			Comment:     aws.String("Test hosted zone"),
			PrivateZone: false,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, err := client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
			Id: result.HostedZone.Id,
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	golden.New(t, golden.WithIgnoreFields(
		"Id",
		"SubmittedAt",
		"NameServers",
		"Location",
		"ResultMetadata",
	)).Assert(t.Name(), result)
}

// Route 53 stores alphabetic characters in names as lowercase letters,
// regardless of how they are specified, and treats a name with and without
// the trailing dot as identical.
func TestRoute53_CreateHostedZone_LowercasesName(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	createZone := func(name, callerReference string) *route53.CreateHostedZoneOutput {
		t.Helper()

		result, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
			Name:            aws.String(name),
			CallerReference: aws.String(callerReference),
		})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_, err := client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
				Id: result.HostedZone.Id,
			})
			if err != nil {
				t.Fatal(err)
			}
		})

		return result
	}

	// A per-run token keeps these zones apart from zones that an interrupted
	// run left on a persisted server. The goldens show it as {token}.
	token := uniqueSuffix()
	wantName := "lowercase-test-" + token + ".example.com."

	createResult := createZone("Lowercase-Test-"+token+".Example.COM", "test-create-hosted-zone-lowercase-"+token)
	zoneID := createResult.HostedZone.Id

	// In ASCII order the guard zone sorts after the zone name without its
	// trailing dot and before the zone itself ('-' is below '.'), so a
	// dnsname query that is not lowercased, or not given its trailing dot,
	// starts at the guard or earlier instead of at the zone under test.
	createZone(strings.TrimSuffix(wantName, ".")+"-guard", "test-create-hosted-zone-lowercase-guard-"+token)

	redact := func(zone *types.HostedZone) *types.HostedZone {
		redacted := *zone
		redacted.Name = aws.String(strings.ReplaceAll(aws.ToString(zone.Name), token, "{token}"))
		redacted.CallerReference = aws.String(strings.ReplaceAll(aws.ToString(zone.CallerReference), token, "{token}"))

		return &redacted
	}

	created := *createResult
	created.HostedZone = redact(createResult.HostedZone)

	golden.New(t, golden.WithIgnoreFields(
		"Id",
		"SubmittedAt",
		"NameServers",
		"Location",
		"ResultMetadata",
	)).Assert(t.Name()+"_create", &created)

	getResult, err := client.GetHostedZone(ctx, &route53.GetHostedZoneInput{
		Id: zoneID,
	})
	if err != nil {
		t.Fatal(err)
	}

	got := *getResult
	got.HostedZone = redact(getResult.HostedZone)

	golden.New(t, golden.WithIgnoreFields(
		"Id",
		"NameServers",
		"ResultMetadata",
	)).Assert(t.Name()+"_get", &got)

	// ListHostedZones returns at most 100 zones per response, so on a server
	// that holds more zones the new one can be on a later page.
	listedName := ""
	pages := route53.NewListHostedZonesPaginator(client, &route53.ListHostedZonesInput{})

	for listedName == "" && pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			t.Fatal(err)
		}

		for _, zone := range page.HostedZones {
			if *zone.Id == *zoneID {
				listedName = *zone.Name
			}
		}
	}

	if listedName != wantName {
		t.Errorf("ListHostedZones name = %q, want %q", listedName, wantName)
	}

	// kumo normalizes the dnsname query like the stored name, so the zone
	// comes first whatever the query's case and with or without the dot.
	for _, dnsName := range []string{"LOWERCASE-test-" + token + ".example.Com", "LOWERCASE-test-" + token + ".example.Com."} {
		byName, err := client.ListHostedZonesByName(ctx, &route53.ListHostedZonesByNameInput{
			DNSName:  aws.String(dnsName),
			MaxItems: aws.Int32(1),
		})
		if err != nil {
			t.Fatalf("ListHostedZonesByName(%q): %v", dnsName, err)
		}

		if len(byName.HostedZones) == 0 {
			t.Errorf("ListHostedZonesByName(%q) returned no zones", dnsName)

			continue
		}

		if first := byName.HostedZones[0]; *first.Id != *zoneID || *first.Name != wantName {
			t.Errorf("ListHostedZonesByName(%q) first zone = %s %q, want %s %q", dnsName, *first.Id, *first.Name, *zoneID, wantName)
		}
	}
}

func TestRoute53_GetHostedZone(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	// Create hosted zone first.
	createResult, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("get-test.example.com"),
		CallerReference: aws.String("test-get-hosted-zone"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, err := client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
			Id: createResult.HostedZone.Id,
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	// Get hosted zone.
	getResult, err := client.GetHostedZone(ctx, &route53.GetHostedZoneInput{
		Id: createResult.HostedZone.Id,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"Id",
		"ResourceRecordSetCount",
		"NameServers",
		"ResultMetadata",
	)).Assert(t.Name(), getResult)
}

func TestRoute53_ListHostedZones(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	// Create hosted zone first.
	createResult, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("list-test.example.com"),
		CallerReference: aws.String("test-list-hosted-zones"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, err := client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
			Id: createResult.HostedZone.Id,
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	// List hosted zones.
	listResult, err := client.ListHostedZones(ctx, &route53.ListHostedZonesInput{})
	if err != nil {
		t.Fatal(err)
	}

	// Find our hosted zone.
	found := false
	for _, zone := range listResult.HostedZones {
		if *zone.Id == *createResult.HostedZone.Id {
			found = true
			break
		}
	}
	if !found {
		t.Error("Hosted zone should be in list")
	}
}

func TestRoute53_DeleteHostedZone(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	// Create hosted zone first.
	createResult, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("delete-test.example.com"),
		CallerReference: aws.String("test-delete-hosted-zone"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Delete hosted zone.
	deleteResult, err := client.DeleteHostedZone(ctx, &route53.DeleteHostedZoneInput{
		Id: createResult.HostedZone.Id,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"Id",
		"SubmittedAt",
		"ResultMetadata",
	)).Assert(t.Name(), deleteResult)

	// Verify it's deleted.
	_, err = client.GetHostedZone(ctx, &route53.GetHostedZoneInput{
		Id: createResult.HostedZone.Id,
	})
	if err == nil {
		t.Error("expected error")
	}
}

func TestRoute53_ChangeResourceRecordSets(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	// Create hosted zone first.
	createResult, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("records-test.example.com"),
		CallerReference: aws.String("test-change-record-sets"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		// Delete records first.
		_, _ = client.ChangeResourceRecordSets(context.Background(), &route53.ChangeResourceRecordSetsInput{
			HostedZoneId: createResult.HostedZone.Id,
			ChangeBatch: &types.ChangeBatch{
				Changes: []types.Change{
					{
						Action: types.ChangeActionDelete,
						ResourceRecordSet: &types.ResourceRecordSet{
							Name: aws.String("www.records-test.example.com."),
							Type: types.RRTypeA,
							TTL:  aws.Int64(300),
							ResourceRecords: []types.ResourceRecord{
								{Value: aws.String("192.0.2.1")},
							},
						},
					},
				},
			},
		})
		_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
			Id: createResult.HostedZone.Id,
		})
	})

	// Create record set.
	changeResult, err := client.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: createResult.HostedZone.Id,
		ChangeBatch: &types.ChangeBatch{
			Comment: aws.String("Adding A record"),
			Changes: []types.Change{
				{
					Action: types.ChangeActionCreate,
					ResourceRecordSet: &types.ResourceRecordSet{
						Name: aws.String("www.records-test.example.com."),
						Type: types.RRTypeA,
						TTL:  aws.Int64(300),
						ResourceRecords: []types.ResourceRecord{
							{Value: aws.String("192.0.2.1")},
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"Id",
		"SubmittedAt",
		"ResultMetadata",
	)).Assert(t.Name(), changeResult)
}

// IDs are generated per request, so they are checked structurally instead of
// against golden values.
func TestRoute53_GeneratedIDs(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	createResult, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("ids-test.example.com"),
		CallerReference: aws.String("test-generated-ids"),
	})
	if err != nil {
		t.Fatal(err)
	}

	record := &types.ResourceRecordSet{
		Name: aws.String("www.ids-test.example.com."),
		Type: types.RRTypeA,
		TTL:  aws.Int64(300),
		ResourceRecords: []types.ResourceRecord{
			{Value: aws.String("192.0.2.1")},
		},
	}

	t.Cleanup(func() {
		// Delete records first.
		_, _ = client.ChangeResourceRecordSets(context.Background(), &route53.ChangeResourceRecordSetsInput{
			HostedZoneId: createResult.HostedZone.Id,
			ChangeBatch: &types.ChangeBatch{
				Changes: []types.Change{
					{Action: types.ChangeActionDelete, ResourceRecordSet: record},
				},
			},
		})
		_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
			Id: createResult.HostedZone.Id,
		})
	})

	changeResult, err := client.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: createResult.HostedZone.Id,
		ChangeBatch: &types.ChangeBatch{
			Changes: []types.Change{
				{Action: types.ChangeActionCreate, ResourceRecordSet: record},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		id     *string
		prefix string
	}{
		{"CreateHostedZone_HostedZoneId", createResult.HostedZone.Id, "/hostedzone/"},
		{"CreateHostedZone_ChangeInfoId", createResult.ChangeInfo.Id, "/change/"},
		{"ChangeResourceRecordSets_ChangeInfoId", changeResult.ChangeInfo.Id, "/change/"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assertRoute53ID(t, aws.ToString(tt.id), tt.prefix)
		})
	}
}

// assertRoute53ID checks that id starts with prefix and that the remainder is
// non-empty, at most maxRoute53IDLength characters, and uppercase letters and
// digits only.
func assertRoute53ID(t *testing.T, id, prefix string) {
	t.Helper()

	bare, ok := strings.CutPrefix(id, prefix)
	if !ok {
		t.Fatalf("ID %q does not start with %q", id, prefix)
	}

	if bare == "" || len(bare) > maxRoute53IDLength {
		t.Errorf("ID %q has %d characters after %q, want 1 to %d", id, len(bare), prefix, maxRoute53IDLength)
	}

	if !route53IDPattern.MatchString(bare) {
		t.Errorf("ID %q contains characters other than uppercase letters and digits after %q", id, prefix)
	}
}

func TestRoute53_ListResourceRecordSets(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	// Create hosted zone first.
	createResult, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("list-records-test.example.com"),
		CallerReference: aws.String("test-list-record-sets"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		// Delete records first.
		_, _ = client.ChangeResourceRecordSets(context.Background(), &route53.ChangeResourceRecordSetsInput{
			HostedZoneId: createResult.HostedZone.Id,
			ChangeBatch: &types.ChangeBatch{
				Changes: []types.Change{
					{
						Action: types.ChangeActionDelete,
						ResourceRecordSet: &types.ResourceRecordSet{
							Name: aws.String("api.list-records-test.example.com."),
							Type: types.RRTypeCname,
							TTL:  aws.Int64(300),
							ResourceRecords: []types.ResourceRecord{
								{Value: aws.String("app.example.com")},
							},
						},
					},
				},
			},
		})
		_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
			Id: createResult.HostedZone.Id,
		})
	})

	// Create a record set.
	_, err = client.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: createResult.HostedZone.Id,
		ChangeBatch: &types.ChangeBatch{
			Changes: []types.Change{
				{
					Action: types.ChangeActionCreate,
					ResourceRecordSet: &types.ResourceRecordSet{
						Name: aws.String("api.list-records-test.example.com."),
						Type: types.RRTypeCname,
						TTL:  aws.Int64(300),
						ResourceRecords: []types.ResourceRecord{
							{Value: aws.String("app.example.com")},
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// List record sets.
	listResult, err := client.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{
		HostedZoneId: createResult.HostedZone.Id,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Find our record.
	found := false
	for _, record := range listResult.ResourceRecordSets {
		if *record.Name == "api.list-records-test.example.com." && record.Type == types.RRTypeCname {
			found = true
			break
		}
	}
	if !found {
		t.Error("Record set should be in list")
	}
}

func TestRoute53_UpsertResourceRecordSet(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	// Create hosted zone first.
	createResult, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("upsert-test.example.com"),
		CallerReference: aws.String("test-upsert-record-set"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		// Delete records first.
		_, _ = client.ChangeResourceRecordSets(context.Background(), &route53.ChangeResourceRecordSetsInput{
			HostedZoneId: createResult.HostedZone.Id,
			ChangeBatch: &types.ChangeBatch{
				Changes: []types.Change{
					{
						Action: types.ChangeActionDelete,
						ResourceRecordSet: &types.ResourceRecordSet{
							Name: aws.String("test.upsert-test.example.com."),
							Type: types.RRTypeA,
							TTL:  aws.Int64(600),
							ResourceRecords: []types.ResourceRecord{
								{Value: aws.String("192.0.2.2")},
							},
						},
					},
				},
			},
		})
		_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
			Id: createResult.HostedZone.Id,
		})
	})

	// Upsert (create) record set.
	_, err = client.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: createResult.HostedZone.Id,
		ChangeBatch: &types.ChangeBatch{
			Changes: []types.Change{
				{
					Action: types.ChangeActionUpsert,
					ResourceRecordSet: &types.ResourceRecordSet{
						Name: aws.String("test.upsert-test.example.com."),
						Type: types.RRTypeA,
						TTL:  aws.Int64(300),
						ResourceRecords: []types.ResourceRecord{
							{Value: aws.String("192.0.2.1")},
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Upsert (update) record set.
	_, err = client.ChangeResourceRecordSets(ctx, &route53.ChangeResourceRecordSetsInput{
		HostedZoneId: createResult.HostedZone.Id,
		ChangeBatch: &types.ChangeBatch{
			Changes: []types.Change{
				{
					Action: types.ChangeActionUpsert,
					ResourceRecordSet: &types.ResourceRecordSet{
						Name: aws.String("test.upsert-test.example.com."),
						Type: types.RRTypeA,
						TTL:  aws.Int64(600),
						ResourceRecords: []types.ResourceRecord{
							{Value: aws.String("192.0.2.2")},
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify update.
	listResult, err := client.ListResourceRecordSets(ctx, &route53.ListResourceRecordSetsInput{
		HostedZoneId: createResult.HostedZone.Id,
	})
	if err != nil {
		t.Fatal(err)
	}

	found := false
	for _, record := range listResult.ResourceRecordSets {
		if *record.Name == "test.upsert-test.example.com." && record.Type == types.RRTypeA {
			found = true
			if *record.TTL != 600 {
				t.Errorf("expected TTL 600, got %d", *record.TTL)
			}
			if *record.ResourceRecords[0].Value != "192.0.2.2" {
				t.Errorf("expected value 192.0.2.2, got %s", *record.ResourceRecords[0].Value)
			}
			break
		}
	}
	if !found {
		t.Error("Updated record set should be in list")
	}
}

func TestRoute53_ListHostedZones_Pagination(t *testing.T) {
	// Not parallel: pagination assertions require a stable view of the
	// hosted zones list, which other parallel tests mutate.
	client := newRoute53Client(t)
	ctx := t.Context()

	// Create multiple hosted zones for pagination test.
	var createdZones []*route53.CreateHostedZoneOutput
	for i := 0; i < 3; i++ {
		result, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
			Name:            aws.String(fmt.Sprintf("pagination-test-%d.example.com", i)),
			CallerReference: aws.String(uniqueName("test-pagination")),
		})
		if err != nil {
			t.Fatal(err)
		}
		createdZones = append(createdZones, result)
	}

	t.Cleanup(func() {
		for _, zone := range createdZones {
			_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
				Id: zone.HostedZone.Id,
			})
		}
	})

	// Test with MaxItems=1 to force pagination.
	firstPage, err := client.ListHostedZones(ctx, &route53.ListHostedZonesInput{
		MaxItems: aws.Int32(1),
	})
	if err != nil {
		t.Fatal(err)
	}
	if *firstPage.MaxItems != 1 {
		t.Errorf("expected MaxItems 1, got %d", *firstPage.MaxItems)
	}
	if len(firstPage.HostedZones) != 1 {
		t.Errorf("expected 1 hosted zone, got %d", len(firstPage.HostedZones))
	}

	// If there are more results, IsTruncated should be true.
	if firstPage.IsTruncated {
		if firstPage.NextMarker == nil || *firstPage.NextMarker == "" {
			t.Error("expected NextMarker to be set when IsTruncated is true")
		}

		// Get the next page using the marker.
		secondPage, err := client.ListHostedZones(ctx, &route53.ListHostedZonesInput{
			MaxItems: aws.Int32(1),
			Marker:   firstPage.NextMarker,
		})
		if err != nil {
			t.Fatal(err)
		}
		if *secondPage.Marker != *firstPage.NextMarker {
			t.Errorf("expected Marker %s, got %s", *firstPage.NextMarker, *secondPage.Marker)
		}
		if len(secondPage.HostedZones) != 1 {
			t.Errorf("expected 1 hosted zone, got %d", len(secondPage.HostedZones))
		}

		// The second page should have a different zone.
		if *firstPage.HostedZones[0].Id == *secondPage.HostedZones[0].Id {
			t.Error("expected different hosted zone IDs on different pages")
		}
	}
}

func TestRoute53_GetChange(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	createResult, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("getchange-test.example.com"),
		CallerReference: aws.String("test-get-change"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
			Id: createResult.HostedZone.Id,
		})
	})

	getResult, err := client.GetChange(ctx, &route53.GetChangeInput{
		Id: createResult.ChangeInfo.Id,
	})
	if err != nil {
		t.Fatal(err)
	}

	if getResult.ChangeInfo == nil || getResult.ChangeInfo.Id == nil {
		t.Fatalf("expected ChangeInfo with Id, got %+v", getResult.ChangeInfo)
	}

	if *getResult.ChangeInfo.Id != *createResult.ChangeInfo.Id {
		t.Errorf("expected change Id %s, got %s", *createResult.ChangeInfo.Id, *getResult.ChangeInfo.Id)
	}

	golden.New(t, golden.WithIgnoreFields(
		"Id", "SubmittedAt", "ResultMetadata",
	)).Assert(t.Name(), getResult)
}

func TestRoute53_GetChange_NotFound(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	_, err := client.GetChange(ctx, &route53.GetChangeInput{
		Id: aws.String("nonexistent-change-id"),
	})
	if err == nil {
		t.Fatal("expected error for nonexistent change, got nil")
	}

	var nfe *types.NoSuchChange
	if !errors.As(err, &nfe) {
		t.Fatalf("expected NoSuchChange error, got %T: %v", err, err)
	}
}

func TestRoute53_TagOperations(t *testing.T) {
	t.Parallel()

	client := newRoute53Client(t)
	ctx := t.Context()

	// Create a hosted zone for tagging.
	createResult, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:            aws.String("tag-test.example.com"),
		CallerReference: aws.String(uniqueName("test-tag-ops")),
	})
	if err != nil {
		t.Fatal(err)
	}

	hostedZoneID := createResult.HostedZone.Id
	// The SDK does not sanitize ResourceId for tag operations, so we must
	// pass the bare zone ID (without the "/hostedzone/" prefix) to avoid
	// percent-encoded slashes in the URL path.
	bareZoneID := aws.String(strings.TrimPrefix(*hostedZoneID, "/hostedzone/"))

	t.Cleanup(func() {
		_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
			Id: hostedZoneID,
		})
	})

	// Add tags.
	_, err = client.ChangeTagsForResource(ctx, &route53.ChangeTagsForResourceInput{
		ResourceType: types.TagResourceTypeHostedzone,
		ResourceId:   bareZoneID,
		AddTags: []types.Tag{
			{Key: aws.String("Environment"), Value: aws.String("test")},
			{Key: aws.String("Project"), Value: aws.String("kumo")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// List tags after adding.
	listResult, err := client.ListTagsForResource(ctx, &route53.ListTagsForResourceInput{
		ResourceType: types.TagResourceTypeHostedzone,
		ResourceId:   bareZoneID,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"ResourceId", "ResultMetadata",
	)).Assert(t.Name()+"_after_add", listResult)

	// Remove one tag.
	_, err = client.ChangeTagsForResource(ctx, &route53.ChangeTagsForResourceInput{
		ResourceType: types.TagResourceTypeHostedzone,
		ResourceId:   bareZoneID,
		RemoveTagKeys: []string{
			"Project",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// List tags after removing.
	listResult, err = client.ListTagsForResource(ctx, &route53.ListTagsForResourceInput{
		ResourceType: types.TagResourceTypeHostedzone,
		ResourceId:   bareZoneID,
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreFields(
		"ResourceId", "ResultMetadata",
	)).Assert(t.Name()+"_after_remove", listResult)
}

func TestRoute53_ListHostedZonesByName(t *testing.T) {
	client := newRoute53Client(t)
	ctx := t.Context()

	// Create three zones with names that span the alphabet so we can verify
	// the ascending-order start filter.
	for _, name := range []string{"alpha.example.com.", "kumo-zone.example.com.", "zeta.example.com."} {
		zoneRes, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
			Name:            aws.String(name),
			CallerReference: aws.String(uniqueName("lhzbn-test")),
		})
		if err != nil {
			t.Fatalf("CreateHostedZone(%s): %v", name, err)
		}

		id := *zoneRes.HostedZone.Id
		t.Cleanup(func() {
			_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{
				Id: aws.String(id),
			})
		})
	}

	// No filter: returns all zones, sorted ascending by name.
	allRes, err := client.ListHostedZonesByName(ctx, &route53.ListHostedZonesByNameInput{})
	if err != nil {
		t.Fatalf("ListHostedZonesByName (no filter): %v", err)
	}

	if got := len(allRes.HostedZones); got < 3 {
		t.Fatalf("ListHostedZonesByName returned %d zones, want at least 3", got)
	}

	for i := 1; i < len(allRes.HostedZones); i++ {
		if *allRes.HostedZones[i-1].Name > *allRes.HostedZones[i].Name {
			t.Errorf("zones not sorted ascending: %q > %q", *allRes.HostedZones[i-1].Name, *allRes.HostedZones[i].Name)
		}
	}

	// Filter by exact name: the first zone in the response is the requested
	// zone (the index-0 contract used by data source-style lookups).
	exactRes, err := client.ListHostedZonesByName(ctx, &route53.ListHostedZonesByNameInput{
		DNSName: aws.String("kumo-zone.example.com"),
	})
	if err != nil {
		t.Fatalf("ListHostedZonesByName (dnsname): %v", err)
	}

	if got := len(exactRes.HostedZones); got == 0 {
		t.Fatal("ListHostedZonesByName(dnsname=kumo-zone.example.com) returned 0 zones")
	}

	if got := *exactRes.HostedZones[0].Name; got != "kumo-zone.example.com." {
		t.Errorf("first zone for exact-name query = %q, want kumo-zone.example.com.", got)
	}
}

func TestRoute53_ListHostedZonesPagingAfterDeletion(t *testing.T) {
	client := newRoute53Client(t)
	ids := make([]string, 0, 8)

	for i := range 8 {
		name := fmt.Sprintf("paging-%d.example.com", i)

		out, err := client.CreateHostedZone(t.Context(), &route53.CreateHostedZoneInput{
			Name:            aws.String(name),
			CallerReference: aws.String(name),
		})
		if err != nil {
			t.Fatal(err)
		}

		// ListHostedZones takes the bare ID as its marker.
		ids = append(ids, strings.TrimPrefix(aws.ToString(out.HostedZone.Id), "/hostedzone/"))

		t.Cleanup(func() {
			_, _ = client.DeleteHostedZone(context.Background(), &route53.DeleteHostedZoneInput{Id: out.HostedZone.Id})
		})
	}

	outcome := readOnAfterDeletion(t, func(t *testing.T, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.ListHostedZones(t.Context(), &route53.ListHostedZonesInput{
			MaxItems: aws.Int32(1),
			Marker:   token,
		})
		if err != nil {
			t.Fatal(err)
		}

		page := make([]string, 0, len(out.HostedZones))
		for _, zone := range out.HostedZones {
			page = append(page, strings.TrimPrefix(aws.ToString(zone.Id), "/hostedzone/"))
		}

		return page, out.NextMarker
	}, firstOfFollowing, ids, func(id string) error {
		_, err := client.DeleteHostedZone(t.Context(), &route53.DeleteHostedZoneInput{Id: aws.String(id)})

		return err
	})

	golden.New(t).Assert(t.Name(), outcome)
}

// The Terraform AWS provider calls UpdateHostedZoneComment when a comment
// changes, with an empty one when it is removed. A private zone stays private.
func TestRoute53_UpdateHostedZoneComment(t *testing.T) {
	client := newRoute53Client(t)
	ctx := t.Context()

	created, err := client.CreateHostedZone(ctx, &route53.CreateHostedZoneInput{
		Name:             aws.String("zz-comment.example"),
		CallerReference:  aws.String(uniqueName("comment")),
		HostedZoneConfig: &types.HostedZoneConfig{Comment: aws.String("before")},
		VPC:              testVPC("vpc-zz-comment"),
	})
	if err != nil {
		t.Fatal(err)
	}

	id := aws.ToString(created.HostedZone.Id)
	deleteZoneOnCleanup(t, client, id)

	update := func(comment string) *types.HostedZoneConfig {
		if _, err := client.UpdateHostedZoneComment(ctx, &route53.UpdateHostedZoneCommentInput{
			Id: aws.String(id), Comment: aws.String(comment),
		}); err != nil {
			t.Fatal(err)
		}

		got, err := client.GetHostedZone(ctx, &route53.GetHostedZoneInput{Id: aws.String(id)})
		if err != nil {
			t.Fatal(err)
		}

		return got.HostedZone.Config
	}

	replaced, removed := update("after"), update("")

	_, tooLong := client.UpdateHostedZoneComment(ctx, &route53.UpdateHostedZoneCommentInput{
		Id: aws.String(id), Comment: aws.String(strings.Repeat("c", 257)),
	})
	_, unknown := client.UpdateHostedZoneComment(ctx, &route53.UpdateHostedZoneCommentInput{Id: aws.String("ZZZMISSING")})

	golden.New(t).Assert(t.Name(), map[string]any{
		"replaced":         replaced,
		"removed":          removed,
		"refusal_too_long": apiErrorOf(t, tooLong),
		"refusal_unknown":  apiErrorOf(t, unknown),
	})
}

// kumo has no reusable delegation sets, so naming one creates no zone.
func TestRoute53_CreateHostedZone_DelegationSet(t *testing.T) {
	client := newRoute53Client(t)

	_, err := client.CreateHostedZone(t.Context(), &route53.CreateHostedZoneInput{
		Name:            aws.String("zz-delegation-set.example"),
		CallerReference: aws.String(uniqueName("delegation-set")),
		DelegationSetId: aws.String("N1PA6795SAMPLE"),
	})

	golden.New(t).Assert(t.Name(), apiErrorOf(t, err))
}
