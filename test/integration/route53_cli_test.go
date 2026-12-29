//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sivchari/golden"
)

// cliHostedZoneIDs returns the HostedZones IDs a list-hosted-zones output
// holds.
func cliHostedZoneIDs(t *testing.T, out []byte) []string {
	t.Helper()

	zones, _ := decodeCLIJSON(t, out)["HostedZones"].([]any)
	ids := make([]string, 0, len(zones))

	for _, zone := range zones {
		fields, _ := zone.(map[string]any)
		id, _ := fields["Id"].(string)
		ids = append(ids, id)
	}

	return ids
}

// createCLIZone creates a hosted zone with the CLI and returns its ID and the
// output.
func createCLIZone(t *testing.T, args ...string) (string, []byte) {
	t.Helper()

	out := runCLI(t, append([]string{"route53", "create-hosted-zone"}, args...)...)
	zone, _ := decodeCLIJSON(t, out)["HostedZone"].(map[string]any)

	id, _ := zone["Id"].(string)
	if id == "" {
		t.Fatalf("create-hosted-zone: no HostedZone.Id in output: %s", out)
	}

	deleteZoneOnCleanup(t, newRoute53Client(t), id)

	return id, out
}

func TestCLI_Route53_HostedZoneAndRecordLifecycle(t *testing.T) {
	ignore := golden.WithIgnoreFields("Id", "CallerReference", "SubmittedAt", "Location", "ResultMetadata")
	// A CallerReference creates one zone, so every run needs its own.
	reference := uniqueName("test-cli-route53")

	id, createOut := createCLIZone(t,
		"--name", "r53-cli.example",
		"--caller-reference", reference,
		"--hosted-zone-config", `{"Comment":"from the CLI"}`,
	)
	golden.New(t, ignore).Assert(t.Name()+"_create", createOut)

	created, _ := decodeCLIJSON(t, createOut)["HostedZone"].(map[string]any)
	if got := created["CallerReference"]; got != reference {
		t.Errorf("CallerReference = %v, want %q", got, reference)
	}

	golden.New(t, ignore).Assert(t.Name()+"_get", runCLI(t, "route53", "get-hosted-zone", "--id", id))

	commentOut := runCLI(t, "route53", "update-hosted-zone-comment", "--id", id, "--comment", "updated by the CLI")
	golden.New(t, ignore).Assert(t.Name()+"_update_comment", commentOut)

	change := func(action, name string) string {
		return fmt.Sprintf(`{"Action":%q,"ResourceRecordSet":{"Name":%q,"Type":"A","TTL":300,`+
			`"ResourceRecords":[{"Value":"192.0.2.1"}]}}`, action, name)
	}

	runCLI(t, "route53", "change-resource-record-sets", "--hosted-zone-id", id, "--change-batch",
		`{"Changes":[`+change("CREATE", "a.r53-cli.example.")+","+change("CREATE", "b.r53-cli.example.")+`]}`)

	// Every page of the record sets is listed.
	names := make([]string, 0, 300)
	for i := range 300 {
		names = append(names, fmt.Sprintf("r%03d.r53-cli.example.", i))
	}

	client := newRoute53Client(t)
	if err := changeRecordSets(t.Context(), client, id, aRecordChanges("CREATE", names)...); err != nil {
		t.Fatal(err)
	}

	var listed struct {
		ResourceRecordSets []struct{ Name string }
	}

	listOut := runCLI(t, "route53", "list-resource-record-sets", "--hosted-zone-id", id)
	if err := json.Unmarshal(listOut, &listed); err != nil {
		t.Fatal(err)
	}

	// The zone's NS and SOA records, a, b and the 300.
	if got := len(listed.ResourceRecordSets); got != 304 {
		t.Errorf("list-resource-record-sets listed %d record sets, want 304", got)
	}

	other, _ := createCLIZone(t, "--name", "r53-cli-other.example", "--caller-reference", uniqueName("test-cli-route53-other"))

	first := cliHostedZoneIDs(t, runCLI(t, "route53", "list-hosted-zones", "--max-items", "1"))
	if len(first) != 1 {
		t.Errorf("list-hosted-zones --max-items 1 listed %d zones", len(first))
	}

	// The marker of the later zone, which no page from the start reaches first.
	later := max(id, other)

	marked := cliHostedZoneIDs(t, runCLI(t, "route53", "list-hosted-zones", "--marker", bareZoneID(later), "--max-items", "1"))
	if len(marked) != 1 || marked[0] != later {
		t.Errorf("list-hosted-zones --marker %s listed %q", bareZoneID(later), marked)
	}

	runCLI(t, "route53", "delete-hosted-zone", "--id", other)

	if _, _, err := execCLI(t, "route53", "get-hosted-zone", "--id", other); err == nil {
		t.Error("get-hosted-zone found a deleted zone")
	}
}

func TestCLI_Route53_PrivateZoneVPCs(t *testing.T) {
	id, _ := createCLIZone(t,
		"--name", "zz-cli-vpcs.example",
		"--caller-reference", uniqueName("zz-cli-vpcs"),
		"--vpc", "VPCRegion=us-east-1,VPCId=vpc-zz-cli-first",
	)
	createCLIZone(t,
		"--name", "zz-cli-vpcs-other.example",
		"--caller-reference", uniqueName("zz-cli-vpcs-other"),
		"--vpc", "VPCRegion=us-east-1,VPCId=vpc-zz-cli-second",
	)

	bare := bareZoneID(id)
	second := []string{
		"--hosted-zone-id", bare, "--vpc", `{"VPCRegion":"us-east-1","VPCId":"vpc-zz-cli-second"}`,
		"--comment", "done",
	}
	ignore := golden.WithIgnoreFields("Id", "CallerReference", "SubmittedAt", "ResultMetadata")

	associated := runCLI(t, append([]string{"route53", "associate-vpc-with-hosted-zone"}, second...)...)
	golden.New(t, ignore).Assert(t.Name()+"_associate", associated)

	// One page of one zone, and the next from its token.
	page := func(extra ...string) (string, string) {
		out := runCLI(t, append([]string{
			"route53", "list-hosted-zones-by-vpc",
			"--vpc-id", "vpc-zz-cli-second", "--vpc-region", "us-east-1", "--max-items", "1",
		}, extra...)...)

		var listed struct {
			HostedZoneSummaries []struct{ HostedZoneID string }
			NextToken           string
		}

		if err := json.Unmarshal(out, &listed); err != nil || len(listed.HostedZoneSummaries) != 1 {
			t.Fatalf("list-hosted-zones-by-vpc: %s (%v)", out, err)
		}

		return listed.HostedZoneSummaries[0].HostedZoneID, listed.NextToken
	}

	firstID, token := page()
	if nextID, _ := page("--next-token", token); nextID == firstID {
		t.Errorf("--next-token lists %s again", firstID)
	}

	disassociated := runCLI(t, append([]string{"route53", "disassociate-vpc-from-hosted-zone"}, second...)...)
	golden.New(t, ignore).Assert(t.Name()+"_disassociate", disassociated)

	golden.New(t, ignore).Assert(t.Name()+"_get", runCLI(t, "route53", "get-hosted-zone", "--id", bare))
}
