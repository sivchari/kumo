package ec2

import (
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/service"
)

const (
	cidrIPv6Doc = "2001:db8::/32"
	groupDB     = "db"
)

func TestCanonicalCIDR(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		cidr    string
		ipv6    bool
		want    string
		wantErr bool
	}{
		{name: "already canonical", cidr: cidrTenSlash8, want: cidrTenSlash8},
		{name: "host bits cleared", cidr: "100.68.0.18/18", want: "100.68.0.0/18"},
		{name: "single host", cidr: "10.1.2.3/32", want: "10.1.2.3/32"},
		{name: "ipv6", cidr: "2001:db8::1/32", ipv6: true, want: cidrIPv6Doc},
		{name: "ipv6 given as ipv4 field", cidr: cidrIPv6Doc, wantErr: true},
		{name: "ipv4 given as ipv6 field", cidr: cidrTenSlash8, ipv6: true, wantErr: true},
		{name: "prefix too long", cidr: "10.0.0.0/33", wantErr: true},
		{name: "no prefix", cidr: "10.0.0.1", wantErr: true},
		{name: "empty", cidr: "", wantErr: true},
		{name: "ipv4-mapped ipv6", cidr: "::ffff:10.0.0.0/104", ipv6: true, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := canonicalCIDR(tt.cidr, tt.ipv6)
			if (err != nil) != tt.wantErr {
				t.Fatalf("canonicalCIDR(%q) error = %v, wantErr %v", tt.cidr, err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("canonicalCIDR(%q) = %q, want %q", tt.cidr, got, tt.want)
			}
		})
	}
}

func TestNormalizePermission(t *testing.T) {
	t.Parallel()

	got, err := normalizePermission(&IPPermission{
		IPProtocol: " TCP ",
		FromPort:   22,
		ToPort:     22,
		IPRanges: []IPRange{{
			CidrIP: "10.1.2.3/8", Description: descSSH,
			RuleMeta: RuleMeta{RuleID: "sgr-client-supplied", Tags: []Tag{{Key: "k", Value: "v"}}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got.IPProtocol != protocolTCP || got.IPRanges[0].CidrIP != cidrTenSlash8 || got.IPRanges[0].Description != descSSH {
		t.Errorf("normalizePermission = %+v", got)
	}

	if got.IPRanges[0].RuleID != "" || got.IPRanges[0].Tags != nil {
		t.Errorf("client-supplied rule identity survived: %+v", got.IPRanges[0].RuleMeta)
	}

	for _, protocol := range []string{"6", "tcp", "TCP"} {
		p, err := normalizePermission(&IPPermission{IPProtocol: protocol})
		if err != nil || p.IPProtocol != protocolTCP {
			t.Errorf("protocol %q normalized to %q, err %v", protocol, p.IPProtocol, err)
		}
	}

	all, err := normalizePermission(&IPPermission{IPProtocol: protocolAll, FromPort: 0, ToPort: 0})
	if err != nil {
		t.Fatal(err)
	}

	if all.FromPort != allPorts || all.ToPort != allPorts {
		t.Errorf("all-traffic ports = %d-%d, want %d-%d", all.FromPort, all.ToPort, allPorts, allPorts)
	}

	if _, err := normalizePermission(&IPPermission{}); err == nil {
		t.Error("a permission with no protocol was accepted")
	}
}

func newRuleTestStore(t *testing.T) (*MemoryStorage, *SecurityGroup, *SecurityGroup) {
	t.Helper()

	store := NewMemoryStorage()

	web, err := store.CreateSecurityGroup(t.Context(), &CreateSecurityGroupRequest{GroupName: "web", GroupDescription: "web"})
	if err != nil {
		t.Fatal(err)
	}

	db, err := store.CreateSecurityGroup(t.Context(), &CreateSecurityGroupRequest{GroupName: groupDB, GroupDescription: groupDB})
	if err != nil {
		t.Fatal(err)
	}

	return store, web, db
}

// withoutDefaultEgress drops the allow-all egress rule every new security group
// carries, so a test can count the rules it authorized itself.
func withoutDefaultEgress(rules []*SecurityGroupRule) []*SecurityGroupRule {
	out := make([]*SecurityGroupRule, 0, len(rules))

	for _, r := range rules {
		if r.IsEgress && r.IPProtocol == protocolAll && r.CidrIPv4 == cidrAllIPv4 {
			continue
		}

		out = append(out, r)
	}

	return out
}

// TestCreateSecurityGroup_DefaultEgressRule checks that a new group carries the
// allow-all egress rule AWS adds, under its own rule ID, in both views.
func TestCreateSecurityGroup_DefaultEgressRule(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()

	sg, err := store.CreateSecurityGroup(t.Context(), &CreateSecurityGroupRequest{GroupName: "default-egress", GroupDescription: "d"})
	if err != nil {
		t.Fatal(err)
	}

	rules, err := store.DescribeSecurityGroupRules(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if len(rules) != 1 {
		t.Fatalf("a new group has %d rules, want only the default egress rule", len(rules))
	}

	got := rules[0]
	want := SecurityGroupRule{
		RuleID: got.RuleID, ARN: got.ARN, GroupID: sg.GroupID, GroupOwnerID: service.AccountID(), IsEgress: true,
		IPProtocol: protocolAll, FromPort: allPorts, ToPort: allPorts, CidrIPv4: cidrAllIPv4,
	}

	if !strings.HasPrefix(got.RuleID, securityGroupRuleIDPrefix) || !reflect.DeepEqual(*got, want) {
		t.Errorf("default egress rule = %+v, want %+v", *got, want)
	}

	groups, err := store.DescribeSecurityGroups(t.Context(), []string{sg.GroupID}, nil)
	if err != nil || len(groups) != 1 {
		t.Fatalf("DescribeSecurityGroups = %v, %v", groups, err)
	}

	if len(groups[0].IngressRules) != 0 || len(groups[0].EgressRules) != 1 || groups[0].EgressRules[0].IPRanges[0].RuleID != got.RuleID {
		t.Errorf("group rules = ingress %+v, egress %+v", groups[0].IngressRules, groups[0].EgressRules)
	}

	// Revoking the exact default rule, as Terraform's aws_security_group does,
	// leaves the group with no egress.
	revoked, err := store.RevokeSecurityGroupRules(t.Context(), sg.GroupID, "", true, []IPPermission{{
		IPProtocol: protocolAll, FromPort: 0, ToPort: 0, IPRanges: []IPRange{{CidrIP: cidrAllIPv4}},
	}}, nil)
	if err != nil || len(revoked) != 1 || revoked[0].RuleID != got.RuleID {
		t.Fatalf("revoke of default egress = %v, %v", revoked, err)
	}
}

func TestAuthorizeSecurityGroupRules_OneRulePerSource(t *testing.T) {
	t.Parallel()

	store, web, db := newRuleTestStore(t)

	rules, err := store.AuthorizeSecurityGroupRules(t.Context(), web.GroupID, "", false, []IPPermission{{
		IPProtocol:       protocolTCP,
		FromPort:         443,
		ToPort:           443,
		IPRanges:         []IPRange{{CidrIP: cidrTenSlash8}, {CidrIP: cidrSeventeenSlash12}},
		IPv6Ranges:       []IPv6Range{{CidrIPv6: cidrIPv6Doc}},
		PrefixListIDs:    []PrefixListRef{{PrefixListID: "pl-0123"}},
		UserIDGroupPairs: []UserIDGroupPair{{GroupName: groupDB, Description: "by name"}},
	}}, []Tag{{Key: "Name", Value: "n"}})
	if err != nil {
		t.Fatal(err)
	}

	if len(rules) != 5 {
		t.Fatalf("got %d rules, want one per source (5)", len(rules))
	}

	ids := make(map[string]bool)

	for _, r := range rules {
		if !strings.HasPrefix(r.RuleID, securityGroupRuleIDPrefix) || len(r.RuleID) != len(securityGroupRuleIDPrefix)+ruleIDHexLength {
			t.Errorf("malformed rule ID %q", r.RuleID)
		}

		ids[r.RuleID] = true

		if r.GroupID != web.GroupID || r.IsEgress || r.GroupOwnerID != service.AccountID() || len(r.Tags) != 1 {
			t.Errorf("unexpected rule %+v", r)
		}
	}

	if len(ids) != 5 {
		t.Errorf("rule IDs are not unique: %v", ids)
	}

	ref := rules[4].ReferencedGroup
	if ref == nil || ref.GroupID != db.GroupID || ref.UserID != service.AccountID() || ref.GroupName != "" {
		t.Errorf("source group named by name was not resolved: %+v", ref)
	}
}

func TestAuthorizeSecurityGroupRules_Rejections(t *testing.T) {
	t.Parallel()

	store, web, _ := newRuleTestStore(t)
	ssh := IPPermission{IPProtocol: protocolTCP, FromPort: 22, ToPort: 22, IPRanges: []IPRange{{CidrIP: cidrTenSlash8}}}

	if _, err := store.AuthorizeSecurityGroupRules(t.Context(), web.GroupID, "", false, []IPPermission{ssh}, nil); err != nil {
		t.Fatal(err)
	}

	bad := []IPPermission{{IPProtocol: protocolTCP, IPRanges: []IPRange{{CidrIP: "nope"}}}}
	noSource := []IPPermission{{IPProtocol: protocolTCP, FromPort: 80, ToPort: 80}}
	twice := []IPPermission{{IPProtocol: protocolTCP, FromPort: 80, ToPort: 80, IPRanges: []IPRange{{CidrIP: cidrTenSlash8}, {CidrIP: cidrTenSlash8}}}}
	hostBits := []IPPermission{{IPProtocol: "6", FromPort: 22, ToPort: 22, IPRanges: []IPRange{{CidrIP: "10.9.9.9/8"}}}}
	missingGroup := []IPPermission{{IPProtocol: protocolTCP, UserIDGroupPairs: []UserIDGroupPair{{GroupID: "sg-missing"}}}}

	tests := []struct {
		name  string
		group string
		perms []IPPermission
		want  string
	}{
		{name: "same rule again", group: web.GroupID, perms: []IPPermission{ssh}, want: errCodeInvalidPermissionDuplicate},
		{name: "same rule with host bits", group: web.GroupID, perms: hostBits, want: errCodeInvalidPermissionDuplicate},
		{name: "duplicate inside one request", group: web.GroupID, perms: twice, want: errCodeInvalidPermissionDuplicate},
		{name: "no source", group: web.GroupID, perms: noSource, want: errCodeMissingParameter},
		{name: "malformed cidr", group: web.GroupID, perms: bad, want: errInvalidParameter},
		{name: "unknown group", group: "sg-missing", perms: []IPPermission{ssh}, want: errCodeInvalidGroupNotFound},
		{name: "unknown source group", group: web.GroupID, perms: missingGroup, want: errCodeInvalidGroupNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := store.AuthorizeSecurityGroupRules(t.Context(), tt.group, "", false, tt.perms, nil)

			var ec2Err *Error
			if !errors.As(err, &ec2Err) || ec2Err.Code != tt.want {
				t.Fatalf("error = %v, want code %s", err, tt.want)
			}
		})
	}
}

// TestAuthorizeSecurityGroupRules_Atomic checks that a rejected request stores
// nothing, even the permissions before the bad one.
func TestAuthorizeSecurityGroupRules_Atomic(t *testing.T) {
	t.Parallel()

	store, web, _ := newRuleTestStore(t)

	_, err := store.AuthorizeSecurityGroupRules(t.Context(), web.GroupID, "", false, []IPPermission{
		{IPProtocol: protocolTCP, FromPort: 8080, ToPort: 8080, IPRanges: []IPRange{{CidrIP: cidrTenSlash8}}},
		{IPProtocol: protocolTCP, IPRanges: []IPRange{{CidrIP: "nope"}}},
	}, nil)
	if err == nil {
		t.Fatal("expected an error")
	}

	all, _ := store.DescribeSecurityGroupRules(t.Context())
	if all = withoutDefaultEgress(all); len(all) != 0 {
		t.Errorf("%d rules stored by a rejected request", len(all))
	}
}

func TestRevokeSecurityGroupRules(t *testing.T) {
	t.Parallel()

	store, web, db := newRuleTestStore(t)
	ctx := t.Context()

	created, err := store.AuthorizeSecurityGroupRules(ctx, web.GroupID, "", false, []IPPermission{{
		IPProtocol: protocolTCP, FromPort: 443, ToPort: 443,
		IPRanges:         []IPRange{{CidrIP: cidrTenSlash8}},
		IPv6Ranges:       []IPv6Range{{CidrIPv6: cidrIPv6Doc}},
		UserIDGroupPairs: []UserIDGroupPair{{GroupID: db.GroupID}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Properties that match nothing revoke nothing and, in the default VPC
	// (which a group created without a VPC ID is in), are not an error.
	revoked, err := store.RevokeSecurityGroupRules(ctx, web.GroupID, "", false, []IPPermission{
		{IPProtocol: protocolTCP, FromPort: 443, ToPort: 443, IPRanges: []IPRange{{CidrIP: cidrOneNineTwo}}},
		{IPProtocol: protocolTCP, FromPort: 80, ToPort: 80, IPRanges: []IPRange{{CidrIP: cidrTenSlash8}}},
	}, nil)
	if err != nil || len(revoked) != 0 {
		t.Fatalf("revoke of non-matching properties = %v, %v", revoked, err)
	}

	// A rule ID of the other direction is not a rule of this side.
	_, err = store.RevokeSecurityGroupRules(ctx, web.GroupID, "", true, nil, []string{created[0].RuleID})

	var ec2Err *Error
	if !errors.As(err, &ec2Err) || ec2Err.Code != errCodeInvalidSecurityGroupRuleIDNotFound {
		t.Fatalf("revoking an ingress rule as egress = %v", err)
	}
}

func TestRevokeSecurityGroupRules_ByPropertiesAndID(t *testing.T) {
	t.Parallel()

	store, web, db := newRuleTestStore(t)
	ctx := t.Context()

	created, err := store.AuthorizeSecurityGroupRules(ctx, web.GroupID, "", false, []IPPermission{{
		IPProtocol: protocolTCP, FromPort: 443, ToPort: 443,
		IPRanges:         []IPRange{{CidrIP: cidrTenSlash8}},
		IPv6Ranges:       []IPv6Range{{CidrIPv6: cidrIPv6Doc}},
		UserIDGroupPairs: []UserIDGroupPair{{GroupID: db.GroupID}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}

	byProps, err := store.RevokeSecurityGroupRules(ctx, web.GroupID, "", false, []IPPermission{{
		IPProtocol: protocolTCP, FromPort: 443, ToPort: 443, IPv6Ranges: []IPv6Range{{CidrIPv6: "2001:db9::/32"}},
	}}, nil)
	if err != nil || len(byProps) != 0 {
		t.Fatalf("a different IPv6 CIDR revoked %v, %v", byProps, err)
	}

	byProps, err = store.RevokeSecurityGroupRules(ctx, web.GroupID, "", false, []IPPermission{{
		IPProtocol: protocolTCP, FromPort: 443, ToPort: 443, IPv6Ranges: []IPv6Range{{CidrIPv6: "2001:db8:1234::/32"}},
	}}, nil)
	if err != nil || len(byProps) != 1 || byProps[0].RuleID != created[1].RuleID {
		t.Fatalf("revoke by IPv6 properties = %v, %v; want %s", byProps, err, created[1].RuleID)
	}

	byID, err := store.RevokeSecurityGroupRules(ctx, web.GroupID, "", false, nil, []string{created[2].RuleID})
	if err != nil || len(byID) != 1 || byID[0].ReferencedGroup == nil || byID[0].ReferencedGroup.GroupID != db.GroupID {
		t.Fatalf("revoke by ID = %v, %v", byID, err)
	}

	left, _ := store.DescribeSecurityGroupRules(ctx)
	if left = withoutDefaultEgress(left); len(left) != 1 || left[0].RuleID != created[0].RuleID {
		t.Errorf("rules left = %v, want only %s", left, created[0].RuleID)
	}

	// Removing the last source drops the permission from the group view.
	if _, err := store.RevokeSecurityGroupRules(ctx, web.GroupID, "", false, nil, []string{created[0].RuleID}); err != nil {
		t.Fatal(err)
	}

	groups, _ := store.DescribeSecurityGroups(ctx, []string{web.GroupID}, nil)
	if len(groups[0].IngressRules) != 0 {
		t.Errorf("ingress permissions left: %+v", groups[0].IngressRules)
	}
}

func TestSecurityGroupRules_StableAcrossRestart(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewMemoryStorage(WithDataDir(dir))

	sg, err := store.CreateSecurityGroup(t.Context(), &CreateSecurityGroupRequest{GroupName: "persist", GroupDescription: "persist"})
	if err != nil {
		t.Fatal(err)
	}

	created, err := store.AuthorizeSecurityGroupRules(t.Context(), sg.GroupID, "", true, []IPPermission{{
		IPProtocol: protocolTCP, FromPort: 443, ToPort: 443, IPRanges: []IPRange{{CidrIP: cidrTenSlash8, Description: "d"}},
	}}, []Tag{{Key: "Name", Value: "kept"}})
	if err != nil {
		t.Fatal(err)
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reloaded := NewMemoryStorage(WithDataDir(dir))

	rules, err := reloaded.DescribeSecurityGroupRules(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	rules = withoutDefaultEgress(rules)

	if len(rules) != 1 || rules[0].RuleID != created[0].RuleID || !rules[0].IsEgress ||
		rules[0].Description != "d" || len(rules[0].Tags) != 1 || rules[0].Tags[0].Value != "kept" {
		t.Errorf("reloaded rules = %+v, want %+v", rules, created)
	}
}

func TestSecurityGroupRules_LegacyStateGetsStableRuleIDs(t *testing.T) {
	t.Parallel()

	// Legacy state has no rule IDs, and may hold the same rule twice because
	// duplicates used to be accepted.
	rule := `{"IPProtocol":"tcp","FromPort":22,"ToPort":22,"IPRanges":[{"CidrIP":"` + cidrTenSlash8 + `","Description":""}]}`
	legacy := `{"securityGroups":{"sg-1":{"GroupID":"sg-1","GroupName":"old","IngressRules":[` + rule + `,` + rule + `],"EgressRules":[]}}}`

	load := func() []*SecurityGroupRule {
		store := NewMemoryStorage()
		if err := store.UnmarshalJSON([]byte(legacy)); err != nil {
			t.Fatal(err)
		}

		rules, err := store.DescribeSecurityGroupRules(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		return rules
	}

	first, restarted := load(), load()

	if len(first) != 2 || first[0].RuleID == first[1].RuleID {
		t.Fatalf("rules from legacy state = %+v, want two distinct IDs", first)
	}

	for i := range first {
		if !strings.HasPrefix(first[i].RuleID, securityGroupRuleIDPrefix) || len(first[i].RuleID) != len(securityGroupRuleIDPrefix)+ruleIDHexLength {
			t.Errorf("malformed legacy rule ID %q", first[i].RuleID)
		}

		if first[i].RuleID != restarted[i].RuleID {
			t.Errorf("rule ID changed across a restart: %s then %s", first[i].RuleID, restarted[i].RuleID)
		}
	}
}

func TestSecurityGroupRules_Tags(t *testing.T) {
	t.Parallel()

	store, web, _ := newRuleTestStore(t)
	ctx := t.Context()

	created, err := store.AuthorizeSecurityGroupRules(ctx, web.GroupID, "", false, []IPPermission{{
		IPProtocol: protocolTCP, FromPort: 22, ToPort: 22, IPRanges: []IPRange{{CidrIP: cidrTenSlash8}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}

	id := created[0].RuleID

	if err := store.CreateTags(ctx, []string{id}, []Tag{{Key: "Env", Value: "dev"}}); err != nil {
		t.Fatal(err)
	}

	descriptions, err := store.DescribeTags(ctx, map[string][]string{"resource-id": {id}})
	if err != nil || len(descriptions) != 1 || descriptions[0].ResourceType != resourceTypeSecurityGroupRule {
		t.Fatalf("DescribeTags = %+v, %v", descriptions, err)
	}

	rules, _ := store.DescribeSecurityGroupRules(ctx)

	selected, _, err := selectSecurityGroupRules(rules, nil, map[string][]string{"tag:Env": {"d*"}}, pageRequest{})
	if err != nil || len(selected) != 1 {
		t.Fatalf("tag filter selected %v, %v", selected, err)
	}

	if err := store.DeleteTags(ctx, []string{id}, nil); err != nil {
		t.Fatal(err)
	}

	rules, _ = store.DescribeSecurityGroupRules(ctx)
	if len(rules[0].Tags) != 0 {
		t.Errorf("tags left after DeleteTags: %+v", rules[0].Tags)
	}
}

func TestSelectSecurityGroupRules(t *testing.T) {
	t.Parallel()

	ruleIDs := []string{"sgr-a", "sgr-b", "sgr-c", "sgr-d", "sgr-e", "sgr-f", "sgr-g"}
	all := make([]*SecurityGroupRule, 0, len(ruleIDs))

	for _, id := range ruleIDs {
		all = append(all, &SecurityGroupRule{RuleID: id, GroupID: "sg-" + id[4:]})
	}

	var walked []string

	token := ""

	for {
		page, next, err := selectSecurityGroupRules(all, nil, nil, pageRequest{MaxResults: 3, NextToken: token})
		if err != nil {
			t.Fatal(err)
		}

		for _, r := range page {
			walked = append(walked, r.RuleID)
		}

		if next == "" {
			break
		}

		token = next
	}

	if !sort.StringsAreSorted(walked) || len(walked) != len(all) {
		t.Errorf("paging walked %v", walked)
	}

	if _, _, err := selectSecurityGroupRules(all, nil, nil, pageRequest{NextToken: "***"}); err == nil {
		t.Error("a malformed token was accepted")
	}

	// A token stays valid when the rule it points at has been revoked.
	_, next, _ := selectSecurityGroupRules(all, nil, nil, pageRequest{MaxResults: 2})
	rest := append(append([]*SecurityGroupRule(nil), all[:2]...), all[3:]...)

	page, _, err := selectSecurityGroupRules(rest, nil, nil, pageRequest{MaxResults: 2, NextToken: next})
	if err != nil || len(page) != 2 || page[0].RuleID != "sgr-d" {
		t.Errorf("page after a revoke = %v, %v", page, err)
	}

	// Filters AND together, values within a filter OR.
	got, _, err := selectSecurityGroupRules(all, nil, map[string][]string{
		"security-group-rule-id": {"sgr-a", "sgr-b", "sgr-c"},
		"group-id":               {"sg-b", "sg-c", "sg-z"},
	}, pageRequest{})
	if err != nil || len(got) != 2 {
		t.Errorf("combined filters selected %v, %v", got, err)
	}
}

func TestParseIPPermissionsFromForm_AllSources(t *testing.T) {
	t.Parallel()

	const (
		peerGroup = "sg-peer"
		ignored   = "ignored"
	)

	form := map[string][]string{
		formKeyIPProtocol1:                              {protocolTCP},
		formKeyFromPort1:                                {"443"},
		formKeyToPort1:                                  {"443"},
		formKeyCidrIP1:                                  {cidrTenSlash8},
		"IpPermissions.1.IpRanges.1.Description":        {"private"},
		"IpPermissions.1.IpRanges.2.CidrIp":             {cidrSeventeenSlash12},
		"IpPermissions.1.IpRanges.2.Description":        {"second"},
		"IpPermissions.1.Ipv6Ranges.1.CidrIpv6":         {cidrIPv6Doc},
		"IpPermissions.1.Ipv6Ranges.1.Description":      {"v6"},
		"IpPermissions.1.PrefixListIds.1.PrefixListId":  {"pl-1"},
		"IpPermissions.1.PrefixListIds.2.PrefixListId":  {"pl-2"},
		"IpPermissions.1.PrefixListIds.2.Description":   {"second list"},
		"IpPermissions.1.Groups.1.GroupId":              {peerGroup},
		"IpPermissions.1.Groups.1.UserId":               {"123456789012"},
		"IpPermissions.1.Groups.1.Description":          {"peer"},
		"IpPermissions.1.Groups.2.GroupName":            {"by-name"},
		"IpPermissions.1.Unknown.1.Field":               {ignored},
		"IpPermissions.x.IpProtocol":                    {ignored},
		"IpPermissions.1":                               {ignored},
		"IpPermissions.1.Ipv6Ranges.not-a-number.Field": {ignored},
	}

	want := []IPPermission{{
		IPProtocol: protocolTCP,
		FromPort:   443,
		ToPort:     443,
		IPRanges: []IPRange{
			{CidrIP: cidrTenSlash8, Description: "private"},
			{CidrIP: cidrSeventeenSlash12, Description: "second"},
		},
		IPv6Ranges:    []IPv6Range{{CidrIPv6: cidrIPv6Doc, Description: "v6"}},
		PrefixListIDs: []PrefixListRef{{PrefixListID: "pl-1"}, {PrefixListID: "pl-2", Description: "second list"}},
		UserIDGroupPairs: []UserIDGroupPair{
			{GroupID: peerGroup, UserID: "123456789012", Description: "peer"},
			{GroupName: "by-name"},
		},
	}}

	if got := parseIPPermissionsFromForm(form); !reflect.DeepEqual(got, want) {
		t.Errorf("parseIPPermissionsFromForm =\n%+v\nwant\n%+v", got, want)
	}
}

func TestPermissionsFromForm_FlatMembers(t *testing.T) {
	t.Parallel()

	perms, err := permissionsFromForm(map[string][]string{
		formKeyFlatIPProtocol: {protocolTCP}, "FromPort": {"22"}, "ToPort": {"22"}, formKeyFlatCidrIP: {cidrTenSlash8},
	})
	if err != nil || len(perms) != 1 || perms[0].IPProtocol != protocolTCP || perms[0].FromPort != 22 || perms[0].IPRanges[0].CidrIP != cidrTenSlash8 {
		t.Fatalf("flat members = %+v, %v", perms, err)
	}

	perms, err = permissionsFromForm(map[string][]string{formKeyFlatIPProtocol: {protocolTCP}, "SourceSecurityGroupName": {groupDB}})
	if err != nil || len(perms) != 1 || perms[0].UserIDGroupPairs[0].GroupName != groupDB {
		t.Fatalf("flat source group = %+v, %v", perms, err)
	}

	if perms, err = permissionsFromForm(map[string][]string{"GroupId": {"sg-1"}}); err != nil || len(perms) != 0 {
		t.Errorf("a request with no rule members = %+v, %v", perms, err)
	}

	_, err = permissionsFromForm(map[string][]string{formKeyIPProtocol1: {protocolTCP}, formKeyFlatCidrIP: {cidrTenSlash8}})

	var ec2Err *Error
	if !errors.As(err, &ec2Err) || ec2Err.Code != errInvalidParameterCombination {
		t.Errorf("flat and nested members together = %v", err)
	}
}

func TestSelectImages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		ids     []string
		owners  []string
		users   []string
		filters map[string][]string
		want    int
		wantErr string
	}{
		{name: "everything", want: len(imageCatalog)},
		{name: "amazon alias", owners: []string{ownerAliasAmazon}, want: 3},
		{name: "canonical by id", owners: []string{canonicalImageOwnerID}, want: 4},
		{name: "any of several owners", owners: []string{ownerAliasAmazon, canonicalImageOwnerID}, want: 7},
		{name: "self owns none", owners: []string{ownerSelf}, want: 0},
		{name: "unrelated account owns none", owners: []string{"123456789012"}, want: 0},
		{name: "name wildcard", filters: map[string][]string{"name": {"al2023-ami-2023.*-x86_64"}}, want: 1},
		{name: "single character wildcard", filters: map[string][]string{"name": {"ubuntu/images/hvm-ssd*/ubuntu-??ble-24.04-*"}}, want: 2},
		{name: "values OR", filters: map[string][]string{"architecture": {"arm64", "x86_64"}}, want: 7},
		{name: "filters AND", filters: map[string][]string{"architecture": {"arm64"}, "owner-alias": {"amazon"}}, want: 1},
		{name: "owner-alias is empty for canonical", filters: map[string][]string{"owner-alias": {"*"}}, want: 3},
		{name: "tag filter", filters: map[string][]string{"tag:Name": {"x"}}, want: 0},
		{name: "executable by all", users: []string{executableByAll}, want: 7},
		{name: "executable by self", users: []string{ownerSelf}, want: 0},
		{name: "by id", ids: []string{imageCatalog[2].ID}, want: 1},
		{name: "unknown filter", filters: map[string][]string{filterBogus: {"x"}}, wantErr: errInvalidParameter},
		{name: "malformed id", ids: []string{"ami-xyz"}, wantErr: errCodeInvalidAMIIDMalformed},
		{name: "unknown id", ids: []string{"ami-0123456789abcdef0"}, wantErr: errCodeInvalidAMIIDNotFound},
		{name: "malformed beats unknown", ids: []string{"ami-0123456789abcdef0", "bogus"}, wantErr: errCodeInvalidAMIIDMalformed},
		{name: "malformed owner", owners: []string{"someone"}, wantErr: errCodeInvalidUserIDMalform},
		{name: "malformed executable user", users: []string{"someone"}, wantErr: errCodeInvalidUserIDMalform},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, _, err := selectImages(tt.ids, tt.owners, tt.users, tt.filters, pageRequest{})

			if tt.wantErr != "" {
				var ec2Err *Error
				if !errors.As(err, &ec2Err) || ec2Err.Code != tt.wantErr {
					t.Fatalf("error = %v, want code %s", err, tt.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if len(got) != tt.want {
				t.Errorf("got %d images, want %d", len(got), tt.want)
			}
		})
	}
}

func TestImageCatalog_Invariants(t *testing.T) {
	t.Parallel()

	seen := make(map[string]bool)

	for i, img := range imageCatalog {
		if !isAMIID(img.ID) {
			t.Errorf("%s is not shaped like an AMI ID", img.ID)
		}

		if seen[img.ID] || seen[img.Name] {
			t.Errorf("duplicate catalog entry %s / %s", img.ID, img.Name)
		}

		seen[img.ID], seen[img.Name] = true, true

		if i > 0 && imageCatalog[i-1].ID >= img.ID {
			t.Errorf("catalog is not ordered by ID at %s", img.ID)
		}

		if img.Architecture != archX86 && img.Architecture != archARM {
			t.Errorf("%s: unexpected architecture %q", img.ID, img.Architecture)
		}
	}
}
