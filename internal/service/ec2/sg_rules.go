package ec2

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"sort"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

const (
	// securityGroupRuleIDPrefix starts every security group rule ID.
	securityGroupRuleIDPrefix = "sgr-"

	// resourceTypeSecurityGroupRule is the TagSpecification resource type of a
	// security group rule.
	resourceTypeSecurityGroupRule = "security-group-rule"

	// protocolAll is the IpProtocol that matches every protocol. AWS reports
	// its ports as allPorts.
	protocolAll = "-1"
	allPorts    = -1

	// cidrAllIPv4 is the IPv4 range that matches every address.
	cidrAllIPv4 = "0.0.0.0/0"

	// minSecurityGroupRulesMaxResults is the smallest MaxResults of
	// DescribeSecurityGroupRules (EC2 API reference).
	minSecurityGroupRulesMaxResults = 5

	// securityGroupRuleARNFormat is region, account ID, rule ID.
	securityGroupRuleARNFormat = "arn:aws:ec2:%s:%s:security-group-rule/%s"

	// ruleIDHexLength is the number of hex digits after the "sgr-" prefix.
	ruleIDHexLength = 17

	errCodeInvalidSecurityGroupRuleIDNotFound = "InvalidSecurityGroupRuleId.NotFound"
	errCodeInvalidPermissionDuplicate         = "InvalidPermission.Duplicate"
	errCodeInvalidPermissionNotFound          = "InvalidPermission.NotFound"
	errCodeMissingParameter                   = "MissingParameter"
)

// ruleSource is one source of an IPPermission. AWS stores one security group
// rule per source, so a ruleSource is the unit that carries a rule ID.
type ruleSource struct {
	cidrIPv4     string
	cidrIPv6     string
	prefixListID string
	group        *UserIDGroupPair
	description  string
	// meta points into the permission the source came from, so writes through
	// it persist.
	meta *RuleMeta
}

// key identifies the source independently of its description and rule ID.
func (s *ruleSource) key() string {
	switch {
	case s.cidrIPv4 != "":
		return "4:" + s.cidrIPv4
	case s.cidrIPv6 != "":
		return "6:" + s.cidrIPv6
	case s.prefixListID != "":
		return "pl:" + s.prefixListID
	case s.group != nil:
		return "sg:" + s.group.GroupID
	}

	return ""
}

// peer renders the source the way AWS words duplicate-rule errors.
func (s *ruleSource) peer() string {
	switch {
	case s.cidrIPv4 != "":
		return s.cidrIPv4
	case s.cidrIPv6 != "":
		return s.cidrIPv6
	case s.prefixListID != "":
		return s.prefixListID
	case s.group != nil:
		return s.group.GroupID
	}

	return ""
}

// grantCount returns the number of sources, which is the number of rules the
// permission stands for.
func (p *IPPermission) grantCount() int {
	return len(p.IPRanges) + len(p.IPv6Ranges) + len(p.PrefixListIDs) + len(p.UserIDGroupPairs)
}

// eachSource calls fn for every source of the permission, IPv4 first.
func (p *IPPermission) eachSource(fn func(src *ruleSource)) {
	srcs := make([]ruleSource, 0, p.grantCount())

	for i := range p.IPRanges {
		r := &p.IPRanges[i]
		srcs = append(srcs, ruleSource{cidrIPv4: r.CidrIP, description: r.Description, meta: &r.RuleMeta})
	}

	for i := range p.IPv6Ranges {
		r := &p.IPv6Ranges[i]
		srcs = append(srcs, ruleSource{cidrIPv6: r.CidrIPv6, description: r.Description, meta: &r.RuleMeta})
	}

	for i := range p.PrefixListIDs {
		r := &p.PrefixListIDs[i]
		srcs = append(srcs, ruleSource{prefixListID: r.PrefixListID, description: r.Description, meta: &r.RuleMeta})
	}

	for i := range p.UserIDGroupPairs {
		r := &p.UserIDGroupPairs[i]
		srcs = append(srcs, ruleSource{group: r, description: r.Description, meta: &r.RuleMeta})
	}

	for i := range srcs {
		fn(&srcs[i])
	}
}

// ruleKey identifies a rule within one side of a security group: protocol,
// port range and source.
func ruleKey(p *IPPermission, s *ruleSource) string {
	return fmt.Sprintf("%s|%d|%d|%s", p.IPProtocol, p.FromPort, p.ToPort, s.key())
}

// duplicateRuleError words an InvalidPermission.Duplicate the way AWS does.
func duplicateRuleError(p *IPPermission, s *ruleSource) error {
	rule := fmt.Sprintf("peer: %s, ALL, ALLOW", s.peer())
	if p.IPProtocol != protocolAll {
		rule = fmt.Sprintf("peer: %s, %s, from port: %d, to port: %d, ALLOW",
			s.peer(), strings.ToUpper(p.IPProtocol), p.FromPort, p.ToPort)
	}

	return &Error{
		Code:    errCodeInvalidPermissionDuplicate,
		Message: fmt.Sprintf("The specified rule %q already exists", rule),
	}
}

// protocolAliases maps the protocol numbers AWS reports by name.
var protocolAliases = map[string]string{
	"1":  "icmp",
	"6":  "tcp",
	"17": "udp",
	"58": "icmpv6",
}

// normalizeProtocol returns the spelling AWS stores for a protocol: lower
// case, with the protocol numbers of icmp, tcp, udp and icmpv6 replaced by
// their names.
func normalizeProtocol(protocol string) string {
	p := strings.ToLower(strings.TrimSpace(protocol))
	if name, ok := protocolAliases[p]; ok {
		return name
	}

	return p
}

// canonicalCIDR returns the canonical form of a CIDR block, which AWS stores
// and reports: host bits are cleared ("100.68.0.18/18" -> "100.68.0.0/18").
func canonicalCIDR(cidr string, ipv6 bool) (string, error) {
	prefix, err := netip.ParsePrefix(cidr)

	ok := err == nil && prefix.Addr().Is4() != ipv6 && !prefix.Addr().Is4In6()
	if !ok {
		return "", &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("CIDR block %s is malformed", cidr),
		}
	}

	return prefix.Masked().String(), nil
}

// normalizePermission returns a copy of p in the form storage keeps: protocol
// and CIDRs canonicalized, ports fixed for the all-traffic protocol, and
// client-supplied rule IDs and tags dropped. It rejects malformed sources.
func normalizePermission(p *IPPermission) (IPPermission, error) {
	if p.portErr != nil {
		return IPPermission{}, p.portErr
	}

	out := IPPermission{IPProtocol: normalizeProtocol(p.IPProtocol)}

	if out.IPProtocol == "" {
		return IPPermission{}, &Error{
			Code:    errCodeMissingParameter,
			Message: "The request must contain the parameter ipProtocol",
		}
	}

	if err := validateProtocol(out.IPProtocol); err != nil {
		return IPPermission{}, err
	}

	var err error

	out.FromPort, out.ToPort, err = canonicalPorts(out.IPProtocol, p.FromPort, p.ToPort, p.omitFromPort, p.omitToPort)
	if err != nil {
		return IPPermission{}, err
	}

	if err := normalizeSources(p, &out); err != nil {
		return IPPermission{}, err
	}

	return out, nil
}

// normalizeSources copies the sources of in to out, canonicalizing CIDRs and
// dropping client-supplied rule IDs and tags.
func normalizeSources(in, out *IPPermission) error {
	for _, r := range in.IPRanges {
		cidr, err := canonicalCIDR(r.CidrIP, false)
		if err != nil {
			return err
		}

		out.IPRanges = append(out.IPRanges, IPRange{CidrIP: cidr, Description: r.Description})
	}

	for _, r := range in.IPv6Ranges {
		cidr, err := canonicalCIDR(r.CidrIPv6, true)
		if err != nil {
			return err
		}

		out.IPv6Ranges = append(out.IPv6Ranges, IPv6Range{CidrIPv6: cidr, Description: r.Description})
	}

	for _, r := range in.PrefixListIDs {
		if r.PrefixListID == "" {
			return &Error{Code: errInvalidParameter, Message: "PrefixListId is required"}
		}

		out.PrefixListIDs = append(out.PrefixListIDs, PrefixListRef{PrefixListID: r.PrefixListID, Description: r.Description})
	}

	for _, r := range in.UserIDGroupPairs {
		if r.GroupID == "" && r.GroupName == "" {
			return &Error{Code: errInvalidParameter, Message: "GroupId or GroupName is required for a source group"}
		}

		out.UserIDGroupPairs = append(out.UserIDGroupPairs, UserIDGroupPair{
			GroupID:     r.GroupID,
			GroupName:   r.GroupName,
			UserID:      r.UserID,
			VpcID:       r.VpcID,
			Description: r.Description,
		})
	}

	return nil
}

// resolveGroupPairsLocked fills in the group ID and owner of every referenced
// security group of p, looking a group named without an ID up in the VPC of
// sg. A referenced group of this account must exist. The caller must hold the
// lock.
func (m *MemoryStorage) resolveGroupPairsLocked(sg *SecurityGroup, p *IPPermission) error {
	for i := range p.UserIDGroupPairs {
		pair := &p.UserIDGroupPairs[i]

		local := pair.UserID == "" || pair.UserID == service.AccountID()

		if pair.GroupID == "" {
			for _, cand := range m.SecurityGroups {
				if cand.GroupName == pair.GroupName && m.vpcScopeLocked(cand.VpcID) == m.vpcScopeLocked(sg.VpcID) {
					pair.GroupID = cand.GroupID

					break
				}
			}

			if pair.GroupID == "" {
				return securityGroupNotFound("", pair.GroupName)
			}
		}

		if _, ok := m.SecurityGroups[pair.GroupID]; !ok && local {
			return securityGroupNotFound(pair.GroupID, "")
		}

		pair.GroupName = ""

		if pair.UserID == "" {
			pair.UserID = service.AccountID()
		}
	}

	return nil
}

// rulesOf returns the rules of one side of the security group.
func (sg *SecurityGroup) rulesOf(egress bool) *[]IPPermission {
	if egress {
		return &sg.EgressRules
	}

	return &sg.IngressRules
}

// defaultEgressPermission returns the rule that allows all outbound traffic,
// which AWS adds to every security group it creates. Clients that want the
// group closed revoke it, as Terraform's aws_security_group does.
func defaultEgressPermission() IPPermission {
	return IPPermission{
		IPProtocol: protocolAll,
		FromPort:   allPorts,
		ToPort:     allPorts,
		IPRanges:   []IPRange{{CidrIP: cidrAllIPv4, RuleMeta: RuleMeta{RuleID: newRuleID()}}},
	}
}

// newRuleID returns a fresh security group rule ID.
func newRuleID() string {
	b := make([]byte, (ruleIDHexLength+1)/2)
	_, _ = rand.Read(b)

	return securityGroupRuleIDPrefix + hex.EncodeToString(b)[:ruleIDHexLength]
}

// eachRuleLocked calls fn for every stored source of every security group,
// with the group and side it belongs to. The caller must hold the lock.
func (m *MemoryStorage) eachRuleLocked(fn func(sg *SecurityGroup, egress bool, p *IPPermission, src *ruleSource)) {
	for _, sg := range m.SecurityGroups {
		for _, egress := range []bool{false, true} {
			rules := *sg.rulesOf(egress)
			for i := range rules {
				rules[i].eachSource(func(src *ruleSource) { fn(sg, egress, &rules[i], src) })
			}
		}
	}
}

// ensureRuleIDsLocked gives every stored source that lacks a rule ID one, so
// state persisted before rule IDs existed becomes addressable. The ID is
// derived from the group, side and rule, so it is the same on every load
// whether or not the state was saved in between. Legacy state may hold the
// same rule twice, so the occurrence number is part of the derivation. The
// caller must hold the lock.
func (m *MemoryStorage) ensureRuleIDsLocked() {
	seen := make(map[string]int)

	m.eachRuleLocked(func(sg *SecurityGroup, egress bool, p *IPPermission, src *ruleSource) {
		if src.meta.RuleID != "" {
			return
		}

		base := fmt.Sprintf("%s|%t|%s", sg.GroupID, egress, ruleKey(p, src))
		seen[base]++

		sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", base, seen[base])))
		src.meta.RuleID = securityGroupRuleIDPrefix + hex.EncodeToString(sum[:])[:ruleIDHexLength]
	})
}

// ruleView builds the DescribeSecurityGroupRules view of one stored source.
func (m *MemoryStorage) ruleView(sg *SecurityGroup, egress bool, p *IPPermission, src *ruleSource) *SecurityGroupRule {
	rule := &SecurityGroupRule{
		RuleID:       src.meta.RuleID,
		ARN:          fmt.Sprintf(securityGroupRuleARNFormat, m.region, service.AccountID(), src.meta.RuleID),
		GroupID:      sg.GroupID,
		GroupOwnerID: service.AccountID(),
		IsEgress:     egress,
		IPProtocol:   p.IPProtocol,
		FromPort:     p.FromPort,
		ToPort:       p.ToPort,
		CidrIPv4:     src.cidrIPv4,
		CidrIPv6:     src.cidrIPv6,
		PrefixListID: src.prefixListID,
		Description:  src.description,
		Tags:         append([]Tag(nil), src.meta.Tags...),
	}

	if p.IPProtocol == protocolAll {
		rule.FromPort, rule.ToPort = allPorts, allPorts
	}

	if src.group != nil {
		ref := *src.group
		ref.RuleMeta = RuleMeta{}
		rule.ReferencedGroup = &ref
	}

	return rule
}

// ruleViewsLocked returns the views of every rule of the permissions of one
// side of sg. The caller must hold the lock.
func (m *MemoryStorage) ruleViewsLocked(sg *SecurityGroup, egress bool, perms []IPPermission) []*SecurityGroupRule {
	var out []*SecurityGroupRule

	for i := range perms {
		perms[i].eachSource(func(src *ruleSource) {
			out = append(out, m.ruleView(sg, egress, &perms[i], src))
		})
	}

	return out
}

// preparePermissionsLocked normalizes permissions into the form storage keeps
// and resolves their referenced groups. The caller must hold the lock.
func (m *MemoryStorage) preparePermissionsLocked(sg *SecurityGroup, permissions []IPPermission) ([]IPPermission, error) {
	prepared := make([]IPPermission, 0, len(permissions))

	for i := range permissions {
		np, err := normalizePermission(&permissions[i])
		if err != nil {
			return nil, err
		}

		if err := m.resolveGroupPairsLocked(sg, &np); err != nil {
			return nil, err
		}

		prepared = append(prepared, np)
	}

	return prepared, nil
}

// checkNewRules rejects prepared permissions that name no source or that
// repeat a stored rule, or each other.
func checkNewRules(existing, prepared []IPPermission) error {
	seen := make(map[string]struct{})

	for i := range existing {
		existing[i].eachSource(func(src *ruleSource) {
			seen[ruleKey(&existing[i], src)] = struct{}{}
		})
	}

	var dup error

	for i := range prepared {
		if prepared[i].grantCount() == 0 {
			return &Error{
				Code:    errCodeMissingParameter,
				Message: "Every rule must name a source: a CIDR IP address range, a prefix list or a source security group",
			}
		}

		prepared[i].eachSource(func(src *ruleSource) {
			k := ruleKey(&prepared[i], src)
			if _, ok := seen[k]; ok && dup == nil {
				dup = duplicateRuleError(&prepared[i], src)
			}

			seen[k] = struct{}{}
		})
	}

	return dup
}

// AuthorizeSecurityGroupRules adds one rule per source of permissions to one
// side of a security group and returns the rules it created. Every rule gets
// the tags. Nothing is stored when any permission is invalid or already
// exists.
func (m *MemoryStorage) AuthorizeSecurityGroupRules(_ context.Context, groupID, groupName string, egress bool, permissions []IPPermission, tags []Tag) ([]*SecurityGroupRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sg := m.findSecurityGroup(groupID, groupName)
	if sg == nil {
		return nil, securityGroupNotFound(groupID, groupName)
	}

	prepared, err := m.preparePermissionsLocked(sg, permissions)
	if err != nil {
		return nil, err
	}

	side := sg.rulesOf(egress)

	if err := checkNewRules(*side, prepared); err != nil {
		return nil, err
	}

	for i := range prepared {
		prepared[i].eachSource(func(src *ruleSource) {
			src.meta.RuleID = newRuleID()

			src.meta.Tags = append([]Tag(nil), tags...)
		})
	}

	start := len(*side)
	*side = append(*side, prepared...)

	created := m.ruleViewsLocked(sg, egress, (*side)[start:])

	m.saveLocked()

	return created, nil
}

// RevokeResult is the outcome of a revoke.
type RevokeResult struct {
	// Revoked holds the rules the revoke removed.
	Revoked []*SecurityGroupRule

	// Unknown holds, one source per permission, the rules named by properties
	// that the group did not hold. Only a group in the default VPC reports
	// them; any other group fails the revoke instead.
	Unknown []IPPermission
}

// RevokeSecurityGroupRules removes rules from one side of a security group and
// returns the rules it removed. It behaves as RevokeSecurityGroupRulesDetailed
// and drops the permissions that matched no rule.
func (m *MemoryStorage) RevokeSecurityGroupRules(ctx context.Context, groupID, groupName string, egress bool, permissions []IPPermission, ruleIDs []string) ([]*SecurityGroupRule, error) {
	res, err := m.RevokeSecurityGroupRulesDetailed(ctx, groupID, groupName, egress, permissions, ruleIDs)
	if err != nil {
		return nil, err
	}

	return res.Revoked, nil
}

// RevokeSecurityGroupRulesDetailed removes rules from one side of a security
// group. The rules are named either by ruleIDs, each of which must be a rule of
// that side, or by permissions, which remove every source that matches a
// stored rule's protocol, port range and source.
//
// A source of permissions that matches no rule is handled as AWS does: a group
// in a non-default VPC fails the whole revoke with InvalidPermission.NotFound
// and removes nothing, while a group in the default VPC succeeds, removes the
// rules that did match and reports the others in RevokeResult.Unknown.
func (m *MemoryStorage) RevokeSecurityGroupRulesDetailed(_ context.Context, groupID, groupName string, egress bool, permissions []IPPermission, ruleIDs []string) (*RevokeResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sg := m.findSecurityGroup(groupID, groupName)
	if sg == nil {
		return nil, securityGroupNotFound(groupID, groupName)
	}

	held := m.ruleViewsLocked(sg, egress, *sg.rulesOf(egress))

	var (
		doomed  map[string]struct{}
		unknown []IPPermission
		err     error
	)

	if len(ruleIDs) > 0 {
		doomed, err = doomedByID(held, ruleIDs)
	} else {
		doomed, unknown, err = m.doomedByProperties(sg, egress, permissions)
	}

	if err != nil {
		return nil, err
	}

	if len(unknown) > 0 && !m.inDefaultVPCLocked(sg) {
		return nil, invalidPermissionNotFound()
	}

	res := &RevokeResult{Unknown: unknown}

	for _, v := range held {
		if _, ok := doomed[v.RuleID]; ok {
			res.Revoked = append(res.Revoked, v)
		}
	}

	if len(doomed) > 0 {
		*sg.rulesOf(egress) = dropRules(*sg.rulesOf(egress), doomed)

		m.saveLocked()
	}

	return res, nil
}

// inDefaultVPCLocked reports whether the security group lives in the default
// VPC. The caller must hold the lock.
func (m *MemoryStorage) inDefaultVPCLocked(sg *SecurityGroup) bool {
	return m.isDefaultVPCLocked(sg.VpcID)
}

// isDefaultVPCLocked reports whether the VPC ID of a resource places it in the
// default VPC. kumo creates no default VPC of its own, so a resource without a
// VPC ID, which AWS places in the account's default VPC, counts as in one. The
// caller must hold the lock.
func (m *MemoryStorage) isDefaultVPCLocked(vpcID string) bool {
	if vpcID == "" {
		return true
	}

	vpc, ok := m.Vpcs[vpcID]

	return ok && vpc.IsDefault
}

// doomedByID returns the set of rule IDs to remove, each of which must be one
// of held.
func doomedByID(held []*SecurityGroupRule, ruleIDs []string) (map[string]struct{}, error) {
	have := make(map[string]struct{}, len(held))
	for _, v := range held {
		have[v.RuleID] = struct{}{}
	}

	doomed := make(map[string]struct{}, len(ruleIDs))

	for _, id := range ruleIDs {
		if _, ok := have[id]; !ok {
			return nil, securityGroupRuleNotFound(id)
		}

		doomed[id] = struct{}{}
	}

	return doomed, nil
}

// doomedByProperties returns the set of rule IDs of one side of sg whose
// protocol, port range and source a permission names, and the named sources
// that match no rule, as one permission each. The caller must hold the lock.
func (m *MemoryStorage) doomedByProperties(sg *SecurityGroup, egress bool, permissions []IPPermission) (map[string]struct{}, []IPPermission, error) {
	prepared, err := m.preparePermissionsLocked(sg, permissions)
	if err != nil {
		return nil, nil, err
	}

	doomed := make(map[string]struct{})
	existing := *sg.rulesOf(egress)
	held := make(map[string]string)

	for i := range existing {
		existing[i].eachSource(func(src *ruleSource) {
			held[ruleKey(&existing[i], src)] = src.meta.RuleID
		})
	}

	var unknown []IPPermission

	for i := range prepared {
		prepared[i].eachSource(func(src *ruleSource) {
			if id, ok := held[ruleKey(&prepared[i], src)]; ok {
				doomed[id] = struct{}{}

				return
			}

			unknown = append(unknown, singleSourcePermission(&prepared[i], src))
		})
	}

	return doomed, unknown, nil
}

// singleSourcePermission returns the permission that names only src, with the
// protocol and ports of p.
func singleSourcePermission(p *IPPermission, src *ruleSource) IPPermission {
	out := IPPermission{IPProtocol: p.IPProtocol, FromPort: p.FromPort, ToPort: p.ToPort}

	switch {
	case src.cidrIPv4 != "":
		out.IPRanges = []IPRange{{CidrIP: src.cidrIPv4, Description: src.description}}
	case src.cidrIPv6 != "":
		out.IPv6Ranges = []IPv6Range{{CidrIPv6: src.cidrIPv6, Description: src.description}}
	case src.prefixListID != "":
		out.PrefixListIDs = []PrefixListRef{{PrefixListID: src.prefixListID, Description: src.description}}
	case src.group != nil:
		pair := *src.group
		pair.RuleMeta = RuleMeta{}
		out.UserIDGroupPairs = []UserIDGroupPair{pair}
	}

	return out
}

// dropRules returns rules without the sources whose rule ID is in doomed. A
// permission left with no source is dropped; one that never had a source is
// kept as it was.
func dropRules(rules []IPPermission, doomed map[string]struct{}) []IPPermission {
	out := make([]IPPermission, 0, len(rules))

	for i := range rules {
		p := rules[i]
		before := p.grantCount()

		p.IPRanges = keepSources(p.IPRanges, doomed, func(r IPRange) string { return r.RuleID })
		p.IPv6Ranges = keepSources(p.IPv6Ranges, doomed, func(r IPv6Range) string { return r.RuleID })
		p.PrefixListIDs = keepSources(p.PrefixListIDs, doomed, func(r PrefixListRef) string { return r.RuleID })
		p.UserIDGroupPairs = keepSources(p.UserIDGroupPairs, doomed, func(r UserIDGroupPair) string { return r.RuleID })

		if before > 0 && p.grantCount() == 0 {
			continue
		}

		out = append(out, p)
	}

	return out
}

// keepSources returns the elements of sources whose rule ID is not doomed.
func keepSources[T any](sources []T, doomed map[string]struct{}, ruleID func(T) string) []T {
	var kept []T

	for _, s := range sources {
		if _, gone := doomed[ruleID(s)]; !gone {
			kept = append(kept, s)
		}
	}

	return kept
}

// DescribeSecurityGroupRules returns every security group rule, ordered by
// rule ID.
func (m *MemoryStorage) DescribeSecurityGroupRules(_ context.Context) ([]*SecurityGroupRule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]*SecurityGroupRule, 0)

	m.eachRuleLocked(func(sg *SecurityGroup, egress bool, p *IPPermission, src *ruleSource) {
		out = append(out, m.ruleView(sg, egress, p, src))
	})

	sort.Slice(out, func(i, j int) bool { return out[i].RuleID < out[j].RuleID })

	return out, nil
}

// ruleMetaLocked finds the stored source that carries the rule ID. The caller
// must hold the lock.
func (m *MemoryStorage) ruleMetaLocked(id string) *RuleMeta {
	var found *RuleMeta

	m.eachRuleLocked(func(_ *SecurityGroup, _ bool, _ *IPPermission, src *ruleSource) {
		if src.meta.RuleID == id {
			found = src.meta
		}
	})

	return found
}

// ruleTagSourcesLocked adds a tag getter for every security group rule to out.
// The caller must hold the lock.
func (m *MemoryStorage) ruleTagSourcesLocked(out map[string]func() []Tag) {
	m.eachRuleLocked(func(_ *SecurityGroup, _ bool, _ *IPPermission, src *ruleSource) {
		meta := src.meta
		out[meta.RuleID] = func() []Tag { return meta.Tags }
	})
}

func securityGroupNotFound(groupID, groupName string) error {
	name := groupID
	if name == "" {
		name = groupName
	}

	return &Error{
		Code:    errCodeInvalidGroupNotFound,
		Message: fmt.Sprintf("The security group '%s' does not exist", name),
	}
}

func invalidPermissionNotFound() error {
	return &Error{
		Code:    errCodeInvalidPermissionNotFound,
		Message: "The specified rule does not exist in this security group.",
	}
}

func securityGroupRuleNotFound(id string) error {
	return &Error{
		Code:    errCodeInvalidSecurityGroupRuleIDNotFound,
		Message: fmt.Sprintf("The security group rule ID '%s' does not exist", id),
	}
}

// filterNameRuleID is the security-group-rule-id filter.
const filterNameRuleID = "security-group-rule-id"

// securityGroupRuleFilterNames are the filters DescribeSecurityGroupRules
// accepts besides "tag:<key>".
var securityGroupRuleFilterNames = []string{filterNameGroupID, filterNameRuleID, filterNameTagKey, filterNameTagValue}

// selectSecurityGroupRules applies SecurityGroupRuleId.N, Filter.N and the
// page request to all, which must be ordered by rule ID.
func selectSecurityGroupRules(all []*SecurityGroupRule, ids []string, filters map[string][]string, page pageRequest) ([]*SecurityGroupRule, string, error) {
	if err := validateTaggedFilterNames(filters, securityGroupRuleFilterNames...); err != nil {
		return nil, "", err
	}

	if len(ids) > 0 {
		held := make(map[string]struct{}, len(all))
		for _, r := range all {
			held[r.RuleID] = struct{}{}
		}

		for _, id := range ids {
			if _, ok := held[id]; !ok {
				return nil, "", securityGroupRuleNotFound(id)
			}
		}
	}

	selected := make([]*SecurityGroupRule, 0, len(all))

	for _, r := range all {
		if len(ids) > 0 && !containsString(ids, r.RuleID) {
			continue
		}

		if matchFilterValues(filters, r.filterValues) {
			selected = append(selected, r)
		}
	}

	return paginate(selected, func(r *SecurityGroupRule) string { return r.RuleID }, page)
}

// filterValues returns the values the rule holds for a filter name.
func (r *SecurityGroupRule) filterValues(name string) []string {
	switch name {
	case filterNameGroupID:
		return []string{r.GroupID}
	case filterNameRuleID:
		return []string{r.RuleID}
	}

	return tagFilterValues(r.Tags, name)
}
