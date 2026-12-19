package ec2

import (
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

const errInvalidParameterCombination = "InvalidParameterCombination"

// AuthorizeSecurityGroupIngress handles the AuthorizeSecurityGroupIngress
// action. Rules are described either by IpPermissions.N or by the flat
// IpProtocol / FromPort / ToPort / CidrIp members; TagSpecification.N with
// ResourceType security-group-rule tags every rule the call creates.
func (s *Service) AuthorizeSecurityGroupIngress(w http.ResponseWriter, r *http.Request) {
	s.authorizeSecurityGroupRules(w, r, false)
}

// AuthorizeSecurityGroupEgress handles the AuthorizeSecurityGroupEgress
// action. It takes the same rule members as ingress, but names its group by
// GroupId only.
func (s *Service) AuthorizeSecurityGroupEgress(w http.ResponseWriter, r *http.Request) {
	s.authorizeSecurityGroupRules(w, r, true)
}

// ruleRequestGroup decodes the request and returns the security group it
// names: by GroupId or GroupName for ingress, by GroupId alone for egress. It
// writes the error response and returns false when the request is malformed.
func ruleRequestGroup(w http.ResponseWriter, r *http.Request, egress bool) (groupID, groupName string, ok bool) {
	var req AuthorizeSecurityGroupIngressRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return "", "", false
	}

	if egress {
		return req.GroupID, "", requireEC2Parameter(w, req.GroupID == "", "GroupId")
	}

	return req.GroupID, req.GroupName, requireEC2Parameter(w, req.GroupID == "" && req.GroupName == "", "GroupId or GroupName")
}

func (s *Service) authorizeSecurityGroupRules(w http.ResponseWriter, r *http.Request, egress bool) {
	groupID, groupName, ok := ruleRequestGroup(w, r, egress)
	if !ok {
		return
	}

	// The form-to-JSON converter doesn't expand the nested
	// IpPermissions.N.* members, so the rules are read from the form.
	perms, err := permissionsFromForm(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	tags := parseTagSpecificationsForResourceType(r.Form, resourceTypeSecurityGroupRule)

	rules, err := s.storage.AuthorizeSecurityGroupRules(r.Context(), groupID, groupName, egress, perms, tags)
	if err != nil {
		handleError(w, err)

		return
	}

	set := XMLSecurityGroupRuleSet{Items: securityGroupRulesToXML(rules)}

	if egress {
		writeEC2XMLResponse(w, XMLAuthorizeSecurityGroupEgressResponse{
			Xmlns: ec2XMLNS, RequestID: uuid.New().String(), Return: true, SecurityGroupRuleSet: set,
		})

		return
	}

	writeEC2XMLResponse(w, XMLAuthorizeSecurityGroupIngressResponse{
		Xmlns: ec2XMLNS, RequestID: uuid.New().String(), Return: true, SecurityGroupRuleSet: set,
	})
}

// RevokeSecurityGroupIngress removes the requested rules from the SG's
// ingress list, named either by SecurityGroupRuleId.N or by rule properties.
// A named rule the group does not hold fails with InvalidPermission.NotFound
// in a non-default VPC and is listed in UnknownIpPermissions in the default
// VPC. terraform aws_security_group calls this on every Update where
// cidr_blocks shrinks, and the aws_vpc_security_group_*_rule resources call it
// with rule IDs on destroy, so the side effect must reach storage.
func (s *Service) RevokeSecurityGroupIngress(w http.ResponseWriter, r *http.Request) {
	s.revokeSecurityGroupRules(w, r, false)
}

// RevokeSecurityGroupEgress is the egress mirror. Egress lookup is by
// GroupID only; AWS doesn't accept GroupName for egress.
func (s *Service) RevokeSecurityGroupEgress(w http.ResponseWriter, r *http.Request) {
	s.revokeSecurityGroupRules(w, r, true)
}

func (s *Service) revokeSecurityGroupRules(w http.ResponseWriter, r *http.Request, egress bool) {
	groupID, groupName, ok := ruleRequestGroup(w, r, egress)
	if !ok {
		return
	}

	ruleIDs := parseIndexedListFromForm(r.Form, "SecurityGroupRuleId")

	perms, err := permissionsFromForm(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	if err := checkRevokeSelectors(ruleIDs, perms); err != nil {
		handleError(w, err)

		return
	}

	res, err := s.storage.RevokeSecurityGroupRulesDetailed(r.Context(), groupID, groupName, egress, perms, ruleIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	set := XMLRevokedSecurityGroupRuleSet{Items: revokedSecurityGroupRulesToXML(res.Revoked)}

	var unknown *XMLIPPermissionSet
	if len(res.Unknown) > 0 {
		unknown = &XMLIPPermissionSet{Items: ipPermissionsToXML(res.Unknown)}
	}

	if egress {
		writeEC2XMLResponse(w, XMLRevokeSecurityGroupEgressResponse{
			Xmlns: ec2XMLNS, RequestID: uuid.New().String(), Return: true, RevokedSecurityGroupRuleSet: set,
			UnknownIPPermissionSet: unknown,
		})

		return
	}

	writeEC2XMLResponse(w, XMLRevokeSecurityGroupIngressResponse{
		Xmlns: ec2XMLNS, RequestID: uuid.New().String(), Return: true, RevokedSecurityGroupRuleSet: set,
		UnknownIPPermissionSet: unknown,
	})
}

// checkRevokeSelectors requires a revoke to name its rules either by rule ID
// or by rule properties.
func checkRevokeSelectors(ruleIDs []string, perms []IPPermission) error {
	switch {
	case len(ruleIDs) > 0 && len(perms) > 0:
		return &Error{
			Code:    errInvalidParameterCombination,
			Message: "A revoke names its rules either by SecurityGroupRuleIds or by rule properties, not by both",
		}
	case len(ruleIDs) == 0 && len(perms) == 0:
		return &Error{
			Code:    errCodeMissingParameter,
			Message: "The request must contain either IpPermissions, SecurityGroupRuleIds or IpProtocol",
		}
	}

	return nil
}

// DescribeSecurityGroupRules handles the DescribeSecurityGroupRules action.
// Honoured parameters: SecurityGroupRuleId.N, Filter.N (group-id,
// security-group-rule-id, tag:<key>), MaxResults (5-1000) and NextToken.
// Rules are derived from the security groups' stored ingress and egress
// rules, so they always agree with DescribeSecurityGroups.
func (s *Service) DescribeSecurityGroupRules(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	page, err := parsePageRequest(r.Form, minSecurityGroupRulesMaxResults, maxSecurityGroupRulesMaxResults)
	if err != nil {
		handleError(w, err)

		return
	}

	all, err := s.storage.DescribeSecurityGroupRules(r.Context())
	if err != nil {
		handleError(w, err)

		return
	}

	rules, next, err := selectSecurityGroupRules(
		all,
		parseIndexedListFromForm(r.Form, "SecurityGroupRuleId"),
		parseFiltersFromForm(r.Form),
		page,
	)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDescribeSecurityGroupRulesResponse{
		Xmlns:                ec2XMLNS,
		RequestID:            uuid.New().String(),
		SecurityGroupRuleSet: XMLSecurityGroupRuleSet{Items: securityGroupRulesToXML(rules)},
		NextToken:            next,
	})
}

// securityGroupRulesToXML converts rules to their wire form.
func securityGroupRulesToXML(rules []*SecurityGroupRule) []XMLSecurityGroupRule {
	out := make([]XMLSecurityGroupRule, 0, len(rules))

	for _, rule := range rules {
		tags := make([]XMLTag, 0, len(rule.Tags))
		for _, t := range rule.Tags {
			tags = append(tags, XMLTag(t))
		}

		x := XMLSecurityGroupRule{
			SecurityGroupRuleID:  rule.RuleID,
			GroupID:              rule.GroupID,
			GroupOwnerID:         rule.GroupOwnerID,
			IsEgress:             rule.IsEgress,
			IPProtocol:           rule.IPProtocol,
			FromPort:             rule.FromPort,
			ToPort:               rule.ToPort,
			CidrIPv4:             rule.CidrIPv4,
			CidrIPv6:             rule.CidrIPv6,
			PrefixListID:         rule.PrefixListID,
			Description:          rule.Description,
			TagSet:               XMLTagSet{Items: tags},
			SecurityGroupRuleArn: rule.ARN,
		}

		if rule.ReferencedGroup != nil {
			x.ReferencedGroupInfo = &XMLReferencedGroupInfo{
				GroupID: rule.ReferencedGroup.GroupID,
				UserID:  rule.ReferencedGroup.UserID,
				VpcID:   rule.ReferencedGroup.VpcID,
			}
		}

		out = append(out, x)
	}

	return out
}

// revokedSecurityGroupRulesToXML converts revoked rules to their wire form.
func revokedSecurityGroupRulesToXML(rules []*SecurityGroupRule) []XMLRevokedSecurityGroupRule {
	out := make([]XMLRevokedSecurityGroupRule, 0, len(rules))

	for _, rule := range rules {
		x := XMLRevokedSecurityGroupRule{
			SecurityGroupRuleID: rule.RuleID,
			GroupID:             rule.GroupID,
			IsEgress:            rule.IsEgress,
			IPProtocol:          rule.IPProtocol,
			FromPort:            rule.FromPort,
			ToPort:              rule.ToPort,
			CidrIPv4:            rule.CidrIPv4,
			CidrIPv6:            rule.CidrIPv6,
			PrefixListID:        rule.PrefixListID,
			Description:         rule.Description,
		}

		if rule.ReferencedGroup != nil {
			x.ReferencedGroupID = rule.ReferencedGroup.GroupID
		}

		out = append(out, x)
	}

	return out
}

// convertToXMLSecurityGroup is the SecurityGroup → wire-shape adapter.
func convertToXMLSecurityGroup(sg *SecurityGroup) XMLSecurityGroup {
	tags := make([]XMLTag, 0, len(sg.Tags))
	for _, t := range sg.Tags {
		tags = append(tags, XMLTag(t))
	}

	return XMLSecurityGroup{
		OwnerID:             service.AccountID(),
		GroupID:             sg.GroupID,
		GroupName:           sg.GroupName,
		GroupDescription:    sg.Description,
		VpcID:               sg.VpcID,
		IPPermissions:       XMLIPPermissionSet{Items: ipPermissionsToXML(sg.IngressRules)},
		IPPermissionsEgress: XMLIPPermissionSet{Items: ipPermissionsToXML(sg.EgressRules)},
		TagSet:              XMLTagSet{Items: tags},
	}
}

// ipPermissionsToXML translates each IPPermission into its wire form. The
// all-traffic protocol carries no ports on the wire, as in AWS.
func ipPermissionsToXML(perms []IPPermission) []XMLIPPermission {
	out := make([]XMLIPPermission, 0, len(perms))

	for i := range perms {
		p := &perms[i]
		x := XMLIPPermission{IPProtocol: p.IPProtocol}

		if p.IPProtocol != protocolAll {
			from, to := p.FromPort, p.ToPort
			x.FromPort, x.ToPort = &from, &to
		}

		x.IPRanges.Items = make([]XMLIPRange, 0, len(p.IPRanges))
		for _, r := range p.IPRanges {
			x.IPRanges.Items = append(x.IPRanges.Items, XMLIPRange{CidrIP: r.CidrIP, Description: r.Description})
		}

		x.IPv6Ranges.Items = make([]XMLIPv6Range, 0, len(p.IPv6Ranges))
		for _, r := range p.IPv6Ranges {
			x.IPv6Ranges.Items = append(x.IPv6Ranges.Items, XMLIPv6Range{CidrIPv6: r.CidrIPv6, Description: r.Description})
		}

		x.PrefixListIDs.Items = make([]XMLPrefixListID, 0, len(p.PrefixListIDs))
		for _, r := range p.PrefixListIDs {
			x.PrefixListIDs.Items = append(x.PrefixListIDs.Items, XMLPrefixListID{PrefixListID: r.PrefixListID, Description: r.Description})
		}

		x.Groups.Items = make([]XMLUserIDGroupPair, 0, len(p.UserIDGroupPairs))
		for _, r := range p.UserIDGroupPairs {
			x.Groups.Items = append(x.Groups.Items, XMLUserIDGroupPair{
				GroupID: r.GroupID, UserID: r.UserID, VpcID: r.VpcID, Description: r.Description,
			})
		}

		out = append(out, x)
	}

	return out
}

// permissionsFromForm reads the rules a request describes: the IpPermissions.N
// members, or the flat IpProtocol / FromPort / ToPort / CidrIp /
// SourceSecurityGroupName members, which describe exactly one rule. A request
// may use only one of the two forms.
func permissionsFromForm(form url.Values) ([]IPPermission, error) {
	perms := parseIPPermissionsFromForm(form)
	flat, hasFlat := flatPermissionFromForm(form)

	switch {
	case len(perms) > 0 && hasFlat:
		return nil, &Error{
			Code:    errInvalidParameterCombination,
			Message: "The flat rule members (IpProtocol, FromPort, ToPort, CidrIp, SourceSecurityGroupName) may not be given beside IpPermissions",
		}
	case hasFlat:
		return []IPPermission{flat}, nil
	}

	return perms, nil
}

// flatPermissionFromForm reads the older single-rule spelling of a permission.
func flatPermissionFromForm(form url.Values) (IPPermission, bool) {
	cidr := form.Get("CidrIp")
	group := form.Get("SourceSecurityGroupName")
	protocol := form.Get("IpProtocol")

	if protocol == "" && cidr == "" && group == "" && form.Get("FromPort") == "" && form.Get("ToPort") == "" {
		return IPPermission{}, false
	}

	p := IPPermission{IPProtocol: protocol}

	p.setPorts(form["FromPort"], form["ToPort"])

	if cidr != "" {
		p.IPRanges = []IPRange{{CidrIP: cidr}}
	}

	if group != "" {
		p.UserIDGroupPairs = []UserIDGroupPair{{GroupName: group, UserID: form.Get("SourceSecurityGroupOwnerId")}}
	}

	return p, true
}

// permissionForm accumulates one IpPermissions.N entry while it is parsed:
// its scalar members and, per source list, the members of each list entry.
type permissionForm struct {
	scalars map[string]string
	lists   map[string]map[int]map[string]string
}

// permissionSourceLists are the source lists of an IpPermission.
var permissionSourceLists = []string{"IpRanges", "Ipv6Ranges", "PrefixListIds", "Groups"}

// parseIPPermissionsFromForm reads the AWS Query wire shape for an
// IpPermissions list — IpPermissions.N.{IpProtocol,FromPort,ToPort} plus the
// nested IpRanges.M.{CidrIp,Description}, Ipv6Ranges.M.{CidrIpv6,Description},
// PrefixListIds.M.{PrefixListId,Description} and
// Groups.M.{GroupId,GroupName,UserId,VpcId,Description} — into the slice the
// storage layer expects. The shared form-to-JSON converter only handles flat
// indexed scalar lists, not the nested member.N.<field> shape, so the
// (Authorize|Revoke)SecurityGroup{Ingress,Egress} handlers need this helper to
// recover the rules from the form directly.
func parseIPPermissionsFromForm(form map[string][]string) []IPPermission {
	byIdx := make(map[int]*permissionForm)

	for key, values := range form {
		applyIPPermissionFormEntry(byIdx, key, values)
	}

	indexes := make([]int, 0, len(byIdx))
	for n := range byIdx {
		indexes = append(indexes, n)
	}

	sort.Ints(indexes)

	out := make([]IPPermission, 0, len(indexes))
	for _, n := range indexes {
		out = append(out, byIdx[n].permission())
	}

	return out
}

// applyIPPermissionFormEntry is a single-key apply for the
// IpPermissions.N.X form shape. Only keys under that prefix are
// considered; everything else is ignored so unrelated form fields
// (e.g. GroupId) don't pollute the result.
func applyIPPermissionFormEntry(byIdx map[int]*permissionForm, key string, values []string) {
	suffix, ok := strings.CutPrefix(key, "IpPermissions.")
	if !ok || len(values) == 0 {
		return
	}

	idx, field, ok := strings.Cut(suffix, ".")
	if !ok {
		return
	}

	n, err := strconv.Atoi(idx)
	if err != nil || n < 1 {
		return
	}

	entry, exists := byIdx[n]
	if !exists {
		entry = &permissionForm{
			scalars: make(map[string]string),
			lists:   make(map[string]map[int]map[string]string),
		}
		byIdx[n] = entry
	}

	list, rest, nested := strings.Cut(field, ".")
	if !nested {
		entry.scalars[field] = values[0]

		return
	}

	if !containsString(permissionSourceLists, list) {
		return
	}

	midx, member, ok := strings.Cut(rest, ".")
	if !ok {
		return
	}

	m, err := strconv.Atoi(midx)
	if err != nil || m < 1 {
		return
	}

	if entry.lists[list] == nil {
		entry.lists[list] = make(map[int]map[string]string)
	}

	if entry.lists[list][m] == nil {
		entry.lists[list][m] = make(map[string]string)
	}

	entry.lists[list][m][member] = values[0]
}

// permission builds the IPPermission from the accumulated members. List
// entries keep the order of their M index.
func (f *permissionForm) permission() IPPermission {
	p := IPPermission{IPProtocol: f.scalars["IpProtocol"]}

	p.setPorts(f.scalarValues("FromPort"), f.scalarValues("ToPort"))

	for _, e := range f.entries("IpRanges") {
		p.IPRanges = append(p.IPRanges, IPRange{CidrIP: e["CidrIp"], Description: e["Description"]})
	}

	for _, e := range f.entries("Ipv6Ranges") {
		p.IPv6Ranges = append(p.IPv6Ranges, IPv6Range{CidrIPv6: e["CidrIpv6"], Description: e["Description"]})
	}

	for _, e := range f.entries("PrefixListIds") {
		p.PrefixListIDs = append(p.PrefixListIDs, PrefixListRef{PrefixListID: e["PrefixListId"], Description: e["Description"]})
	}

	for _, e := range f.entries("Groups") {
		p.UserIDGroupPairs = append(p.UserIDGroupPairs, UserIDGroupPair{
			GroupID:     e["GroupId"],
			GroupName:   e["GroupName"],
			UserID:      e["UserId"],
			VpcID:       e["VpcId"],
			Description: e["Description"],
		})
	}

	return p
}

// scalarValues returns the value of a scalar member, or nil when the request
// left it out.
func (f *permissionForm) scalarValues(member string) []string {
	v, ok := f.scalars[member]
	if !ok {
		return nil
	}

	return []string{v}
}

// entries returns the members of each entry of a source list, ordered by M.
func (f *permissionForm) entries(list string) []map[string]string {
	byIdx := f.lists[list]

	indexes := make([]int, 0, len(byIdx))
	for m := range byIdx {
		indexes = append(indexes, m)
	}

	sort.Ints(indexes)

	out := make([]map[string]string, 0, len(indexes))
	for _, m := range indexes {
		out = append(out, byIdx[m])
	}

	return out
}
