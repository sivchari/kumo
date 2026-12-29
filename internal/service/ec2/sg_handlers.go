package ec2

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// CreateSecurityGroup handles the CreateSecurityGroup action.
func (s *Service) CreateSecurityGroup(w http.ResponseWriter, r *http.Request) {
	var req CreateSecurityGroupRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	// AWS stores a name without its trailing spaces, so the checks of the
	// name apply to it that way too.
	req.GroupName = strings.TrimRight(req.GroupName, " ")

	if !requireEC2Parameter(w, req.GroupName == "", "GroupName") {
		return
	}

	if !requireEC2Parameter(w, req.GroupDescription == "", "GroupDescription") {
		return
	}

	sg, err := s.storage.CreateSecurityGroup(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	tags, ok := s.tagCreated(w, r, sg.GroupID, "security-group")
	if !ok {
		return
	}

	resp := XMLCreateSecurityGroupResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
		GroupID:   sg.GroupID,
	}

	if len(tags) > 0 {
		set := convertToXMLTagSet(tags)
		resp.TagSet = &set
	}

	writeEC2XMLResponse(w, resp)
}

// DeleteSecurityGroup handles the DeleteSecurityGroup action.
func (s *Service) DeleteSecurityGroup(w http.ResponseWriter, r *http.Request) {
	var req DeleteSecurityGroupRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.GroupID == "" && req.GroupName == "", "GroupId or GroupName") {
		return
	}

	err := s.storage.DeleteSecurityGroup(r.Context(), req.GroupID, req.GroupName)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteSecurityGroupResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeSecurityGroups handles the DescribeSecurityGroups action. It honours
// GroupId.N, GroupName.N, Filter.N, MaxResults and NextToken. Without any,
// every SG in storage is returned. GroupName.N names a group of the default VPC
// only; the group-name filter matches in every VPC.
func (s *Service) DescribeSecurityGroups(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	groupIDs := parseIndexedListFromForm(r.Form, "GroupId")
	groupNames := parseIndexedListFromForm(r.Form, "GroupName")

	sgs, err := s.storage.DescribeSecurityGroups(r.Context(), groupIDs, groupNames)
	if err != nil {
		handleError(w, err)

		return
	}

	referenced, err := s.referencedGroupNames(r.Context(), parseFiltersFromForm(r.Form))
	if err != nil {
		handleError(w, err)

		return
	}

	sgs, next, err := describePage(securityGroupFilters(referenced), sgs,
		func(sg *SecurityGroup) string { return sg.GroupID }, r.Form, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLSecurityGroup, 0, len(sgs))
	for _, sg := range sgs {
		items = append(items, convertToXMLSecurityGroup(sg))
	}

	writeEC2XMLResponse(w, XMLDescribeSecurityGroupsResponse{
		Xmlns:             ec2XMLNS,
		RequestID:         uuid.New().String(),
		SecurityGroupInfo: XMLSecurityGroupInfo{Items: items},
		NextToken:         next,
	})
}
