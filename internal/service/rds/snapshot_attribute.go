package rds

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"regexp"
	"slices"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

const (
	// paramDBSnapshotIdentifier is the parameter that names a DB snapshot.
	paramDBSnapshotIdentifier = "DBSnapshotIdentifier"
	// attributeRestore is the one attribute a DB snapshot has: who may copy or
	// restore it.
	attributeRestore = "restore"
	// restoreAll is the restore value that makes a snapshot public.
	restoreAll = "all"
	// maxRestoreAccounts is how many accounts AWS lets a snapshot be shared with.
	maxRestoreAccounts = 20
)

// accountIDPattern matches an AWS account ID.
var accountIDPattern = regexp.MustCompile(`^\d{12}$`)

// ModifyDBSnapshotAttribute removes and then adds values of the restore
// attribute of a DB snapshot, and returns the snapshot.
func (m *MemoryStorage) ModifyDBSnapshotAttribute(_ context.Context, input *ModifyDBSnapshotAttributeInput) (*DBSnapshot, error) {
	if err := checkSnapshotAttribute(input); err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	id := rdsapi.StoredIdentifier(m.Snapshots, input.DBSnapshotIdentifier)

	snapshot, exists := m.Snapshots[id]
	if !exists {
		return nil, &Error{
			Code:    errDBSnapshotNotFound,
			Message: fmt.Sprintf("DB snapshot not found: %s", id),
		}
	}

	if snapshot.Encrypted && slices.Contains(input.ValuesToAdd, restoreAll) {
		return nil, &Error{
			Code:    errInvalidParameterValue,
			Message: "Encrypted DB snapshots can not be shared publicly.",
		}
	}

	accounts, err := restoreAccounts(snapshot.RestoreAccounts, input.ValuesToAdd, input.ValuesToRemove)
	if err != nil {
		return nil, err
	}

	snapshot.RestoreAccounts = accounts

	m.saveLocked()

	return cloneSnapshot(snapshot), nil
}

// checkSnapshotAttribute returns an InvalidParameterValue error if input names
// an attribute DB snapshots do not have, or a value it cannot hold.
func checkSnapshotAttribute(input *ModifyDBSnapshotAttributeInput) error {
	if input.AttributeName != attributeRestore {
		return &Error{
			Code:    errInvalidParameterValue,
			Message: fmt.Sprintf("Invalid attribute name %q. The only attribute of a DB snapshot is restore.", input.AttributeName),
		}
	}

	for _, value := range slices.Concat(input.ValuesToAdd, input.ValuesToRemove) {
		if value != restoreAll && !accountIDPattern.MatchString(value) {
			return &Error{
				Code:    errInvalidParameterValue,
				Message: fmt.Sprintf("Invalid value %q. It must be an AWS account ID or all.", value),
			}
		}
	}

	return nil
}

// restoreAccounts returns current without the values of remove and with those
// of add, each once. It does not change current.
func restoreAccounts(current, add, remove []string) ([]string, error) {
	accounts := slices.DeleteFunc(slices.Clone(current), func(value string) bool { return slices.Contains(remove, value) })

	for _, value := range add {
		if !slices.Contains(accounts, value) {
			accounts = append(accounts, value)
		}
	}

	shared := len(accounts)
	if slices.Contains(accounts, restoreAll) {
		shared--
	}

	if shared > maxRestoreAccounts {
		return nil, &Error{
			Code:    errSharedSnapshotQuotaExceeded,
			Message: fmt.Sprintf("A DB snapshot can not be shared with more than %d accounts.", maxRestoreAccounts),
		}
	}

	return accounts, nil
}

// DescribeDBSnapshotAttributes handles the DescribeDBSnapshotAttributes action.
func (s *Service) DescribeDBSnapshotAttributes(w http.ResponseWriter, r *http.Request) {
	var req DescribeDBSnapshotAttributesInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	// An empty identifier would describe every snapshot.
	if req.DBSnapshotIdentifier == "" {
		rdsapi.WriteMissingParameter(w, paramDBSnapshotIdentifier)

		return
	}

	snapshots, err := s.storage.DescribeDBSnapshots(r.Context(), req.DBSnapshotIdentifier)
	if err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLDescribeDBSnapshotAttributesResponse{
		Xmlns:     rdsXMLNS,
		Result:    snapshotAttributesResult(&snapshots[0]),
		RequestID: uuid.New().String(),
	})
}

// ModifyDBSnapshotAttribute handles the ModifyDBSnapshotAttribute action.
func (s *Service) ModifyDBSnapshotAttribute(w http.ResponseWriter, r *http.Request) {
	var req ModifyDBSnapshotAttributeInput
	if err := readQueryRequest(r, &req); err != nil {
		rdsapi.WriteError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	switch {
	case req.DBSnapshotIdentifier == "":
		rdsapi.WriteMissingParameter(w, paramDBSnapshotIdentifier)

		return
	case req.AttributeName == "":
		rdsapi.WriteMissingParameter(w, "AttributeName")

		return
	}

	snapshot, err := s.storage.ModifyDBSnapshotAttribute(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	rdsapi.WriteXML(w, XMLModifyDBSnapshotAttributeResponse{
		Xmlns:     rdsXMLNS,
		Result:    snapshotAttributesResult(snapshot),
		RequestID: uuid.New().String(),
	})
}

func snapshotAttributesResult(snapshot *DBSnapshot) XMLDBSnapshotAttributesResult {
	return XMLDBSnapshotAttributesResult{
		DBSnapshotIdentifier: snapshot.DBSnapshotIdentifier,
		// AWS lists the restore attribute even while it has no value.
		DBSnapshotAttributes: XMLDBSnapshotAttributes{Items: []XMLDBSnapshotAttribute{{
			AttributeName:   attributeRestore,
			AttributeValues: XMLAttributeValues{Items: snapshot.RestoreAccounts},
		}}},
	}
}

// XMLDescribeDBSnapshotAttributesResponse is the XML response for
// DescribeDBSnapshotAttributes.
type XMLDescribeDBSnapshotAttributesResponse struct {
	XMLName   xml.Name                      `xml:"DescribeDBSnapshotAttributesResponse"`
	Xmlns     string                        `xml:"xmlns,attr"`
	Result    XMLDBSnapshotAttributesResult `xml:"DescribeDBSnapshotAttributesResult>DBSnapshotAttributesResult"`
	RequestID string                        `xml:"ResponseMetadata>RequestId"`
}

// XMLModifyDBSnapshotAttributeResponse is the XML response for
// ModifyDBSnapshotAttribute.
type XMLModifyDBSnapshotAttributeResponse struct {
	XMLName   xml.Name                      `xml:"ModifyDBSnapshotAttributeResponse"`
	Xmlns     string                        `xml:"xmlns,attr"`
	Result    XMLDBSnapshotAttributesResult `xml:"ModifyDBSnapshotAttributeResult>DBSnapshotAttributesResult"`
	RequestID string                        `xml:"ResponseMetadata>RequestId"`
}

// XMLDBSnapshotAttributesResult is the XML representation of the attributes of
// a DB snapshot.
type XMLDBSnapshotAttributesResult struct {
	DBSnapshotIdentifier string                  `xml:"DBSnapshotIdentifier"`
	DBSnapshotAttributes XMLDBSnapshotAttributes `xml:"DBSnapshotAttributes"`
}

// XMLDBSnapshotAttributes is a list of XML DB snapshot attributes.
type XMLDBSnapshotAttributes struct {
	Items []XMLDBSnapshotAttribute `xml:"DBSnapshotAttribute"`
}

// XMLDBSnapshotAttribute is the XML representation of a DB snapshot attribute.
type XMLDBSnapshotAttribute struct {
	AttributeName   string             `xml:"AttributeName"`
	AttributeValues XMLAttributeValues `xml:"AttributeValues"`
}

// XMLAttributeValues is a list of attribute values.
type XMLAttributeValues struct {
	Items []string `xml:"AttributeValue"`
}
