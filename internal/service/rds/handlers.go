// Package rds implements the RDS service handlers.
package rds

import (
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

const rdsXMLNS = "http://rds.amazonaws.com/doc/2014-10-31/"

// DispatchAction routes the request to the appropriate handler based on Action parameter.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	action := extractAction(r)

	handler, ok := s.actionHandlers()[action]
	if !ok {
		writeError(w, errInvalidParameterValue, fmt.Sprintf("The action '%s' is not valid", action), http.StatusBadRequest)

		return
	}

	handler(w, r)
}

func (s *Service) actionHandlers() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"CreateDBInstance":          s.CreateDBInstance,
		"DeleteDBInstance":          s.DeleteDBInstance,
		"DescribeDBInstances":       s.DescribeDBInstances,
		"ModifyDBInstance":          s.ModifyDBInstance,
		"StartDBInstance":           s.StartDBInstance,
		"StopDBInstance":            s.StopDBInstance,
		"RebootDBInstance":          s.RebootDBInstance,
		"StartDBCluster":            s.StartDBCluster,
		"StopDBCluster":             s.StopDBCluster,
		"CreateDBClusterSnapshot":   s.CreateDBClusterSnapshot,
		"CreateDBCluster":           s.CreateDBCluster,
		"DeleteDBCluster":           s.DeleteDBCluster,
		"DescribeDBClusters":        s.DescribeDBClusters,
		"ModifyDBCluster":           s.ModifyDBCluster,
		"DescribeGlobalClusters":    s.DescribeGlobalClusters,
		"CreateDBSnapshot":          s.CreateDBSnapshot,
		"DeleteDBSnapshot":          s.DeleteDBSnapshot,
		"DescribeDBSnapshots":       s.DescribeDBSnapshots,
		"DeleteDBClusterSnapshot":   s.DeleteDBClusterSnapshot,
		"CreateDBSubnetGroup":       s.CreateDBSubnetGroup,
		"DescribeDBSubnetGroups":    s.DescribeDBSubnetGroups,
		"ModifyDBSubnetGroup":       s.ModifyDBSubnetGroup,
		"DeleteDBSubnetGroup":       s.DeleteDBSubnetGroup,
		"CreateDBParameterGroup":    s.CreateDBParameterGroup,
		"DescribeDBParameterGroups": s.DescribeDBParameterGroups,
		"ModifyDBParameterGroup":    s.ModifyDBParameterGroup,
		"ResetDBParameterGroup":     s.ResetDBParameterGroup,
		"DeleteDBParameterGroup":    s.DeleteDBParameterGroup,
		"DescribeDBParameters":      s.DescribeDBParameters,
		"ListTagsForResource":       s.ListTagsForResource,
		"AddTagsToResource":         s.AddTagsToResource,
		"RemoveTagsFromResource":    s.RemoveTagsFromResource,

		"DescribeDBClusterSnapshots":   s.DescribeDBClusterSnapshots,
		"DescribeDBSnapshotAttributes": s.DescribeDBSnapshotAttributes,
		"ModifyDBSnapshotAttribute":    s.ModifyDBSnapshotAttribute,

		"CreateDBClusterParameterGroup":    s.CreateDBClusterParameterGroup,
		"DescribeDBClusterParameterGroups": s.DescribeDBClusterParameterGroups,
		"ModifyDBClusterParameterGroup":    s.ModifyDBClusterParameterGroup,
		"ResetDBClusterParameterGroup":     s.ResetDBClusterParameterGroup,
		"DeleteDBClusterParameterGroup":    s.DeleteDBClusterParameterGroup,
		"DescribeDBClusterParameters":      s.DescribeDBClusterParameters,
	}
}

// CreateDBInstance handles the CreateDBInstance action.
func (s *Service) CreateDBInstance(w http.ResponseWriter, r *http.Request) {
	var req CreateDBInstanceInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBInstanceIdentifier == "" {
		missingParameter(w, "DBInstanceIdentifier")

		return
	}

	if req.DBInstanceClass == "" {
		missingParameter(w, "DBInstanceClass")

		return
	}

	if req.Engine == "" {
		missingParameter(w, "Engine")

		return
	}

	req.DBParameterGroupName = normalizeParameterGroupName(req.DBParameterGroupName)

	err := cmp.Or(rdsapi.CheckNewIdentifier("DBInstanceIdentifier", req.DBInstanceIdentifier),
		checkPromotionTier(req.PromotionTier), rdsapi.CheckPort(req.Port),
		checkBackupRetention(req.BackupRetentionPeriod))
	if err != nil {
		handleError(w, err)

		return
	}

	instance, err := s.storage.CreateDBInstance(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLCreateDBInstanceResponse{
		Xmlns:      rdsXMLNS,
		DBInstance: convertToXMLDBInstance(instance),
		RequestID:  uuid.New().String(),
	})
}

// DeleteDBInstance handles the DeleteDBInstance action.
func (s *Service) DeleteDBInstance(w http.ResponseWriter, r *http.Request) {
	var req DeleteDBInstanceInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBInstanceIdentifier == "" {
		missingParameter(w, "DBInstanceIdentifier")

		return
	}

	instance, err := s.storage.DeleteDBInstance(r.Context(), req.DBInstanceIdentifier, req.SkipFinalSnapshot,
		rdsapi.WithFinalSnapshot(req.FinalDBSnapshotIdentifier))
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLDeleteDBInstanceResponse{
		Xmlns:      rdsXMLNS,
		DBInstance: convertToXMLDBInstance(instance),
		RequestID:  uuid.New().String(),
	})
}

// DescribeDBInstances handles the DescribeDBInstances action.
func (s *Service) DescribeDBInstances(w http.ResponseWriter, r *http.Request) {
	var req DescribeDBInstancesInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	filters, err := rdsapi.InstanceFilters(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	instances, err := s.storage.DescribeDBInstances(r.Context(), req.DBInstanceIdentifier)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlInstances := make([]XMLDBInstance, 0, len(instances))

	for i := range instances {
		if filters.Match(instanceFilterTarget(&instances[i])) {
			xmlInstances = append(xmlInstances, convertToXMLDBInstance(&instances[i]))
		}
	}

	page, marker, err := rdsapi.PageDescribe(r.Form, xmlInstances, func(i XMLDBInstance) string { return i.DBInstanceIdentifier })
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLDescribeDBInstancesResponse{
		Xmlns:       rdsXMLNS,
		DBInstances: XMLDBInstances{Items: page},
		Marker:      marker,
		RequestID:   uuid.New().String(),
	})
}

// ModifyDBInstance handles the ModifyDBInstance action.
func (s *Service) ModifyDBInstance(w http.ResponseWriter, r *http.Request) {
	var req ModifyDBInstanceInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBInstanceIdentifier == "" {
		missingParameter(w, "DBInstanceIdentifier")

		return
	}

	req.DBParameterGroupName = normalizeParameterGroupName(req.DBParameterGroupName)

	err := cmp.Or(rdsapi.CheckNewIdentifier("NewDBInstanceIdentifier", req.NewDBInstanceIdentifier),
		checkPromotionTier(req.PromotionTier), rdsapi.CheckPort(positive(req.DBPortNumber)),
		checkBackupRetention(req.BackupRetentionPeriod))
	if err != nil {
		handleError(w, err)

		return
	}

	instance, err := s.storage.ModifyDBInstance(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLModifyDBInstanceResponse{
		Xmlns:      rdsXMLNS,
		DBInstance: convertToXMLDBInstance(instance),
		RequestID:  uuid.New().String(),
	})
}

// StartDBInstance handles the StartDBInstance action.
func (s *Service) StartDBInstance(w http.ResponseWriter, r *http.Request) {
	var req StartDBInstanceInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBInstanceIdentifier == "" {
		missingParameter(w, "DBInstanceIdentifier")

		return
	}

	instance, err := s.storage.StartDBInstance(r.Context(), req.DBInstanceIdentifier)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLStartDBInstanceResponse{
		Xmlns:      rdsXMLNS,
		DBInstance: convertToXMLDBInstance(instance),
		RequestID:  uuid.New().String(),
	})
}

// StopDBInstance handles the StopDBInstance action.
func (s *Service) StopDBInstance(w http.ResponseWriter, r *http.Request) {
	var req StopDBInstanceInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBInstanceIdentifier == "" {
		missingParameter(w, "DBInstanceIdentifier")

		return
	}

	if err := rdsapi.CheckSnapshotIdentifier("DBSnapshotIdentifier", req.DBSnapshotIdentifier); err != nil {
		handleError(w, err)

		return
	}

	instance, err := s.storage.StopDBInstance(r.Context(), req.DBInstanceIdentifier, WithStopSnapshot(req.DBSnapshotIdentifier))
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLStopDBInstanceResponse{
		Xmlns:      rdsXMLNS,
		DBInstance: convertToXMLDBInstance(instance),
		RequestID:  uuid.New().String(),
	})
}

// CreateDBCluster handles the CreateDBCluster action.
func (s *Service) CreateDBCluster(w http.ResponseWriter, r *http.Request) {
	var req CreateDBClusterInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBClusterIdentifier == "" {
		missingParameter(w, "DBClusterIdentifier")

		return
	}

	if req.Engine == "" {
		missingParameter(w, "Engine")

		return
	}

	identifierErr := rdsapi.CheckNewIdentifier("DBClusterIdentifier", req.DBClusterIdentifier)
	if err := cmp.Or(identifierErr, rdsapi.CheckPort(req.Port), checkClusterRetention(req.BackupRetentionPeriod)); err != nil {
		handleError(w, err)

		return
	}

	cluster, err := s.storage.CreateDBCluster(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLCreateDBClusterResponse{
		Xmlns:     rdsXMLNS,
		DBCluster: convertToXMLDBCluster(cluster),
		RequestID: uuid.New().String(),
	})
}

// DeleteDBCluster handles the DeleteDBCluster action.
func (s *Service) DeleteDBCluster(w http.ResponseWriter, r *http.Request) {
	var req DeleteDBClusterInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBClusterIdentifier == "" {
		missingParameter(w, "DBClusterIdentifier")

		return
	}

	var (
		cluster *DBCluster
		err     error
	)

	final := rdsapi.WithFinalSnapshot(req.FinalDBSnapshotIdentifier)

	if req.DeleteDBInstances {
		cluster, err = s.storage.DeleteDBClusterAndInstances(r.Context(), req.DBClusterIdentifier,
			final, rdsapi.WithSkipFinalSnapshot(req.SkipFinalSnapshot))
	} else {
		cluster, err = s.storage.DeleteDBCluster(r.Context(), req.DBClusterIdentifier, req.SkipFinalSnapshot, final)
	}

	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLDeleteDBClusterResponse{
		Xmlns:     rdsXMLNS,
		DBCluster: convertToXMLDBCluster(cluster),
		RequestID: uuid.New().String(),
	})
}

// DescribeDBClusters handles the DescribeDBClusters action.
func (s *Service) DescribeDBClusters(w http.ResponseWriter, r *http.Request) {
	var req DescribeDBClustersInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	filters, err := rdsapi.ClusterFilters(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	clusters, err := s.storage.DescribeDBClusters(r.Context(), req.DBClusterIdentifier)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlClusters := make([]XMLDBCluster, 0, len(clusters))

	for i := range clusters {
		if filters.Match(clusterFilterTarget(&clusters[i])) {
			xmlClusters = append(xmlClusters, convertToXMLDBCluster(&clusters[i]))
		}
	}

	page, marker, err := rdsapi.PageDescribe(r.Form, xmlClusters, func(c XMLDBCluster) string { return c.DBClusterIdentifier })
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLDescribeDBClustersResponse{
		Xmlns:      rdsXMLNS,
		DBClusters: XMLDBClusters{Items: page},
		Marker:     marker,
		RequestID:  uuid.New().String(),
	})
}

// ModifyDBCluster handles the ModifyDBCluster action.
func (s *Service) ModifyDBCluster(w http.ResponseWriter, r *http.Request) {
	var req ModifyDBClusterInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBClusterIdentifier == "" {
		missingParameter(w, "DBClusterIdentifier")

		return
	}

	identifierErr := rdsapi.CheckNewIdentifier("NewDBClusterIdentifier", req.NewDBClusterIdentifier)
	if err := cmp.Or(identifierErr, rdsapi.CheckPort(req.Port), checkClusterRetention(req.BackupRetentionPeriod)); err != nil {
		handleError(w, err)

		return
	}

	cluster, err := s.storage.ModifyDBCluster(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLModifyDBClusterResponse{
		Xmlns:     rdsXMLNS,
		DBCluster: convertToXMLDBCluster(cluster),
		RequestID: uuid.New().String(),
	})
}

// DescribeGlobalClusters handles the DescribeGlobalClusters action.
func (s *Service) DescribeGlobalClusters(w http.ResponseWriter, r *http.Request) {
	response, err := rdsapi.DescribeGlobalClusters(r, rdsXMLNS)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, response)
}

// CreateDBSnapshot handles the CreateDBSnapshot action.
func (s *Service) CreateDBSnapshot(w http.ResponseWriter, r *http.Request) {
	var req CreateDBSnapshotInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBSnapshotIdentifier == "" {
		missingParameter(w, paramDBSnapshotIdentifier)

		return
	}

	if req.DBInstanceIdentifier == "" {
		missingParameter(w, "DBInstanceIdentifier")

		return
	}

	snapshot, err := s.storage.CreateDBSnapshot(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLCreateDBSnapshotResponse{
		Xmlns:      rdsXMLNS,
		DBSnapshot: convertToXMLDBSnapshot(snapshot),
		RequestID:  uuid.New().String(),
	})
}

// DeleteDBSnapshot handles the DeleteDBSnapshot action.
func (s *Service) DeleteDBSnapshot(w http.ResponseWriter, r *http.Request) {
	var req DeleteDBSnapshotInput
	if err := readQueryRequest(r, &req); err != nil {
		writeError(w, errInvalidParameterValue, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.DBSnapshotIdentifier == "" {
		missingParameter(w, paramDBSnapshotIdentifier)

		return
	}

	snapshot, err := s.storage.DeleteDBSnapshot(r.Context(), req.DBSnapshotIdentifier)
	if err != nil {
		handleError(w, err)

		return
	}

	writeXMLResponse(w, XMLDeleteDBSnapshotResponse{
		Xmlns:      rdsXMLNS,
		DBSnapshot: convertToXMLDBSnapshot(snapshot),
		RequestID:  uuid.New().String(),
	})
}

// Helper functions.

// checkPromotionTier returns an InvalidParameterValue error if tier is set to
// one outside the range AWS accepts.
func checkPromotionTier(tier *int32) error {
	if err := (&rdsapi.InstanceSettings{PromotionTier: tier}).Check(); err != nil {
		return fmt.Errorf("failed to check the promotion tier: %w", err)
	}

	return nil
}

// checkClusterRetention returns an InvalidParameterValue error if a DB cluster
// cannot keep its backups for days.
func checkClusterRetention(days *int32) error {
	if err := (&rdsapi.ClusterSettings{BackupRetentionPeriod: days}).Check(); err != nil {
		return fmt.Errorf("failed to check the backup retention period: %w", err)
	}

	return nil
}

func instanceFilterTarget(instance *DBInstance) *rdsapi.FilterTarget {
	return &rdsapi.FilterTarget{
		ARN:        instance.DBInstanceArn,
		ID:         instance.DBInstanceIdentifier,
		ClusterID:  instance.DBClusterIdentifier,
		Engine:     instance.Engine,
		ResourceID: instance.DbiResourceID,
	}
}

func clusterFilterTarget(cluster *DBCluster) *rdsapi.FilterTarget {
	return &rdsapi.FilterTarget{
		ARN:       cluster.DBClusterArn,
		ID:        cluster.DBClusterIdentifier,
		ClusterID: cluster.DBClusterIdentifier,
		Engine:    cluster.Engine,
	}
}

// readQueryRequest decodes the body of a Query protocol request into v.
func readQueryRequest(r *http.Request, v any) error {
	if err := rdsapi.ReadQueryRequest(r, v); err != nil {
		return fmt.Errorf("failed to read request: %w", err)
	}

	return nil
}

func extractAction(r *http.Request) string {
	target := r.Header.Get("X-Amz-Target")
	if target != "" {
		if idx := strings.LastIndex(target, "."); idx >= 0 {
			return target[idx+1:]
		}
	}

	return r.URL.Query().Get("Action")
}

func writeXMLResponse(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code, message string, status int) {
	requestID := uuid.New().String()

	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("x-amzn-RequestId", requestID)
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(XMLErrorResponse{
		Error: XMLError{
			Code:    code,
			Message: message,
		},
		RequestID: requestID,
	})
}

func handleError(w http.ResponseWriter, err error) {
	var rdsErr *Error
	if errors.As(err, &rdsErr) {
		writeError(w, rdsErr.Code, rdsErr.Message, statusForCode(rdsErr.Code))

		return
	}

	if errors.Is(err, ErrSubnetResolverNotConfigured) {
		writeError(w, errInternalFailure, err.Error(), http.StatusInternalServerError)

		return
	}

	writeError(w, errInternalFailure, "Internal server error", http.StatusInternalServerError)
}

// statusForCode returns the HTTP status the RDS model assigns to code: 404 for
// the NotFound faults and 400 for every other client error.
func statusForCode(code string) int {
	switch code {
	case errDBInstanceNotFound, errDBClusterNotFound, errDBSnapshotNotFound, rdsapi.CodeClusterSnapshotNotFound,
		errDBSubnetGroupNotFound, errDBParameterGroupNotFound, rdsapi.CodeGlobalClusterNotFound,
		rdsapi.CodeClusterParameterGroupNotFound:
		return http.StatusNotFound
	default:
		return http.StatusBadRequest
	}
}

// Conversion functions.

func convertToXMLDBInstance(inst *DBInstance) XMLDBInstance {
	var endpoint *XMLEndpoint
	if inst.Endpoint != nil {
		endpoint = &XMLEndpoint{
			Address:      inst.Endpoint.Address,
			Port:         inst.Endpoint.Port,
			HostedZoneID: inst.Endpoint.HostedZoneID,
		}
	}

	var dbSubnetGroup *XMLDBSubnetGroup

	if inst.DBSubnetGroup != nil {
		converted := convertToXMLDBSubnetGroup(inst.DBSubnetGroup)
		dbSubnetGroup = &converted
	}

	vpcSecurityGroups := make([]XMLVpcSecurityGroupMembership, 0, len(inst.VpcSecurityGroups))
	for _, sg := range inst.VpcSecurityGroups {
		vpcSecurityGroups = append(vpcSecurityGroups, XMLVpcSecurityGroupMembership(sg))
	}

	return XMLDBInstance{
		DBInstanceIdentifier:       inst.DBInstanceIdentifier,
		DBInstanceClass:            inst.DBInstanceClass,
		Engine:                     inst.Engine,
		EngineVersion:              inst.EngineVersion,
		DBInstanceStatus:           inst.DBInstanceStatus,
		MasterUsername:             inst.MasterUsername,
		DBName:                     inst.DBName,
		Endpoint:                   endpoint,
		AllocatedStorage:           inst.AllocatedStorage,
		InstanceCreateTime:         inst.InstanceCreateTime.UTC().Format("2006-01-02T15:04:05.000Z"),
		DBInstanceArn:              inst.DBInstanceArn,
		StorageType:                inst.StorageType,
		MultiAZ:                    inst.MultiAZ,
		AvailabilityZone:           inst.AvailabilityZone,
		BackupRetentionPeriod:      inst.BackupRetentionPeriod,
		PreferredBackupWindow:      inst.PreferredBackupWindow,
		PreferredMaintenanceWindow: inst.PreferredMaintenanceWindow,
		PubliclyAccessible:         inst.PubliclyAccessible,
		StorageEncrypted:           inst.StorageEncrypted,
		DeletionProtection:         inst.DeletionProtection,
		VpcSecurityGroups:          XMLVpcSecurityGroups{Items: vpcSecurityGroups},
		DBSubnetGroup:              dbSubnetGroup,
		DBParameterGroups:          convertToXMLDBParameterGroupStatuses(inst.DBParameterGroups),
		TagList:                    convertToXMLTagList(inst.Tags),
		DBClusterIdentifier:        inst.DBClusterIdentifier,
		DbiResourceID:              inst.DbiResourceID,
		AutoMinorVersionUpgrade:    inst.AutoMinorVersionUpgrade,
		PromotionTier:              inst.PromotionTier,
		CopyTagsToSnapshot:         inst.CopyTagsToSnapshot,
		XMLInstanceSettings:        inst.xml(),
	}
}

func convertToXMLTagList(tags []Tag) XMLTagList {
	items := make([]XMLTag, 0, len(tags))
	for _, tag := range tags {
		items = append(items, XMLTag(tag))
	}

	return XMLTagList{Items: items}
}

func convertToXMLDBCluster(cluster *DBCluster) XMLDBCluster {
	vpcSecurityGroups := make([]XMLVpcSecurityGroupMembership, 0, len(cluster.VpcSecurityGroups))
	for _, sg := range cluster.VpcSecurityGroups {
		vpcSecurityGroups = append(vpcSecurityGroups, XMLVpcSecurityGroupMembership(sg))
	}

	members := make([]XMLDBClusterMember, 0, len(cluster.DBClusterMembers))
	for _, m := range cluster.DBClusterMembers {
		members = append(members, XMLDBClusterMember{
			DBInstanceIdentifier:          m.DBInstanceIdentifier,
			IsClusterWriter:               m.IsClusterWriter,
			DBClusterParameterGroupStatus: m.DBClusterParameterGroupStatus,
			PromotionTier:                 m.PromotionTier,
		})
	}

	return XMLDBCluster{
		DBClusterIdentifier: cluster.DBClusterIdentifier,
		DBClusterArn:        cluster.DBClusterArn,
		Engine:              cluster.Engine,
		EngineVersion:       cluster.EngineVersion,
		Status:              cluster.Status,
		MasterUsername:      cluster.MasterUsername,
		DatabaseName:        cluster.DatabaseName,
		Endpoint:            cluster.Endpoint,
		ReaderEndpoint:      cluster.ReaderEndpoint,
		Port:                cluster.Port,
		AllocatedStorage:    cluster.AllocatedStorage,
		ClusterCreateTime:   cluster.ClusterCreateTime.UTC().Format("2006-01-02T15:04:05.000Z"),
		MultiAZ:             cluster.MultiAZ,
		AvailabilityZones:   XMLAvailabilityZones{Items: cluster.AvailabilityZones},
		DBClusterMembers:    XMLDBClusterMembers{Items: members},
		VpcSecurityGroups:   XMLVpcSecurityGroups{Items: vpcSecurityGroups},
		StorageEncrypted:    cluster.StorageEncrypted,
		DeletionProtection:  cluster.DeletionProtection,
		DBSubnetGroup:       cluster.DBSubnetGroupName,
		TagList:             convertToXMLTagList(cluster.Tags),
		EngineMode:          cluster.EngineMode,
		CopyTagsToSnapshot:  cluster.CopyTagsToSnapshot,
		DbClusterResourceID: cluster.DbClusterResourceID,
		XMLClusterSettings:  cluster.xml(),

		DBClusterParameterGroup: cmp.Or(cluster.DBClusterParameterGroupName,
			rdsapi.DefaultClusterParameterGroup(cluster.Engine, cluster.EngineVersion)),
	}
}

func convertToXMLDBSnapshot(snapshot *DBSnapshot) XMLDBSnapshot {
	return XMLDBSnapshot{
		DBSnapshotIdentifier: snapshot.DBSnapshotIdentifier,
		DBSnapshotArn:        snapshot.DBSnapshotArn,
		DBInstanceIdentifier: snapshot.DBInstanceIdentifier,
		Engine:               snapshot.Engine,
		EngineVersion:        snapshot.EngineVersion,
		Status:               snapshot.Status,
		SnapshotType:         snapshot.SnapshotType,
		SnapshotCreateTime:   snapshot.SnapshotCreateTime.UTC().Format("2006-01-02T15:04:05.000Z"),
		AllocatedStorage:     snapshot.AllocatedStorage,
		Port:                 snapshot.Port,
		AvailabilityZone:     snapshot.AvailabilityZone,
		MasterUsername:       snapshot.MasterUsername,
		StorageType:          snapshot.StorageType,
		Encrypted:            snapshot.Encrypted,
		TagList:              convertToXMLTagList(snapshot.Tags),
		DbiResourceID:        snapshot.DbiResourceID,
	}
}

// XML response types.

// XMLCreateDBInstanceResponse is the XML response for CreateDBInstance.
type XMLCreateDBInstanceResponse struct {
	XMLName    xml.Name      `xml:"CreateDBInstanceResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	DBInstance XMLDBInstance `xml:"CreateDBInstanceResult>DBInstance"`
	RequestID  string        `xml:"ResponseMetadata>RequestId"`
}

// XMLDeleteDBInstanceResponse is the XML response for DeleteDBInstance.
type XMLDeleteDBInstanceResponse struct {
	XMLName    xml.Name      `xml:"DeleteDBInstanceResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	DBInstance XMLDBInstance `xml:"DeleteDBInstanceResult>DBInstance"`
	RequestID  string        `xml:"ResponseMetadata>RequestId"`
}

// XMLDescribeDBInstancesResponse is the XML response for DescribeDBInstances.
type XMLDescribeDBInstancesResponse struct {
	XMLName     xml.Name       `xml:"DescribeDBInstancesResponse"`
	Xmlns       string         `xml:"xmlns,attr"`
	DBInstances XMLDBInstances `xml:"DescribeDBInstancesResult>DBInstances"`
	Marker      string         `xml:"DescribeDBInstancesResult>Marker,omitempty"`
	RequestID   string         `xml:"ResponseMetadata>RequestId"`
}

// XMLModifyDBInstanceResponse is the XML response for ModifyDBInstance.
type XMLModifyDBInstanceResponse struct {
	XMLName    xml.Name      `xml:"ModifyDBInstanceResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	DBInstance XMLDBInstance `xml:"ModifyDBInstanceResult>DBInstance"`
	RequestID  string        `xml:"ResponseMetadata>RequestId"`
}

// XMLStartDBInstanceResponse is the XML response for StartDBInstance.
type XMLStartDBInstanceResponse struct {
	XMLName    xml.Name      `xml:"StartDBInstanceResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	DBInstance XMLDBInstance `xml:"StartDBInstanceResult>DBInstance"`
	RequestID  string        `xml:"ResponseMetadata>RequestId"`
}

// XMLStopDBInstanceResponse is the XML response for StopDBInstance.
type XMLStopDBInstanceResponse struct {
	XMLName    xml.Name      `xml:"StopDBInstanceResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	DBInstance XMLDBInstance `xml:"StopDBInstanceResult>DBInstance"`
	RequestID  string        `xml:"ResponseMetadata>RequestId"`
}

// XMLRebootDBInstanceResponse is the XML response for RebootDBInstance.
type XMLRebootDBInstanceResponse struct {
	XMLName    xml.Name      `xml:"RebootDBInstanceResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	DBInstance XMLDBInstance `xml:"RebootDBInstanceResult>DBInstance"`
	RequestID  string        `xml:"ResponseMetadata>RequestId"`
}

// XMLStartDBClusterResponse is the XML response for StartDBCluster.
type XMLStartDBClusterResponse struct {
	XMLName   xml.Name     `xml:"StartDBClusterResponse"`
	Xmlns     string       `xml:"xmlns,attr"`
	DBCluster XMLDBCluster `xml:"StartDBClusterResult>DBCluster"`
	RequestID string       `xml:"ResponseMetadata>RequestId"`
}

// XMLStopDBClusterResponse is the XML response for StopDBCluster.
type XMLStopDBClusterResponse struct {
	XMLName   xml.Name     `xml:"StopDBClusterResponse"`
	Xmlns     string       `xml:"xmlns,attr"`
	DBCluster XMLDBCluster `xml:"StopDBClusterResult>DBCluster"`
	RequestID string       `xml:"ResponseMetadata>RequestId"`
}

// XMLCreateDBClusterResponse is the XML response for CreateDBCluster.
type XMLCreateDBClusterResponse struct {
	XMLName   xml.Name     `xml:"CreateDBClusterResponse"`
	Xmlns     string       `xml:"xmlns,attr"`
	DBCluster XMLDBCluster `xml:"CreateDBClusterResult>DBCluster"`
	RequestID string       `xml:"ResponseMetadata>RequestId"`
}

// XMLDeleteDBClusterResponse is the XML response for DeleteDBCluster.
type XMLDeleteDBClusterResponse struct {
	XMLName   xml.Name     `xml:"DeleteDBClusterResponse"`
	Xmlns     string       `xml:"xmlns,attr"`
	DBCluster XMLDBCluster `xml:"DeleteDBClusterResult>DBCluster"`
	RequestID string       `xml:"ResponseMetadata>RequestId"`
}

// XMLDescribeDBClustersResponse is the XML response for DescribeDBClusters.
type XMLDescribeDBClustersResponse struct {
	XMLName    xml.Name      `xml:"DescribeDBClustersResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	DBClusters XMLDBClusters `xml:"DescribeDBClustersResult>DBClusters"`
	Marker     string        `xml:"DescribeDBClustersResult>Marker,omitempty"`
	RequestID  string        `xml:"ResponseMetadata>RequestId"`
}

// XMLModifyDBClusterResponse is the XML response for ModifyDBCluster.
type XMLModifyDBClusterResponse struct {
	XMLName   xml.Name     `xml:"ModifyDBClusterResponse"`
	Xmlns     string       `xml:"xmlns,attr"`
	DBCluster XMLDBCluster `xml:"ModifyDBClusterResult>DBCluster"`
	RequestID string       `xml:"ResponseMetadata>RequestId"`
}

// XMLCreateDBSnapshotResponse is the XML response for CreateDBSnapshot.
type XMLCreateDBSnapshotResponse struct {
	XMLName    xml.Name      `xml:"CreateDBSnapshotResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	DBSnapshot XMLDBSnapshot `xml:"CreateDBSnapshotResult>DBSnapshot"`
	RequestID  string        `xml:"ResponseMetadata>RequestId"`
}

// XMLDeleteDBSnapshotResponse is the XML response for DeleteDBSnapshot.
type XMLDeleteDBSnapshotResponse struct {
	XMLName    xml.Name      `xml:"DeleteDBSnapshotResponse"`
	Xmlns      string        `xml:"xmlns,attr"`
	DBSnapshot XMLDBSnapshot `xml:"DeleteDBSnapshotResult>DBSnapshot"`
	RequestID  string        `xml:"ResponseMetadata>RequestId"`
}

// XMLDBInstance is the XML representation of a DB instance.
type XMLDBInstance struct {
	DBInstanceIdentifier       string                       `xml:"DBInstanceIdentifier"`
	DBInstanceClass            string                       `xml:"DBInstanceClass"`
	Engine                     string                       `xml:"Engine"`
	EngineVersion              string                       `xml:"EngineVersion,omitempty"`
	DBInstanceStatus           string                       `xml:"DBInstanceStatus"`
	MasterUsername             string                       `xml:"MasterUsername,omitempty"`
	DBName                     string                       `xml:"DBName,omitempty"`
	Endpoint                   *XMLEndpoint                 `xml:"Endpoint,omitempty"`
	AllocatedStorage           int32                        `xml:"AllocatedStorage"`
	InstanceCreateTime         string                       `xml:"InstanceCreateTime"`
	DBInstanceArn              string                       `xml:"DBInstanceArn"`
	StorageType                string                       `xml:"StorageType,omitempty"`
	MultiAZ                    bool                         `xml:"MultiAZ"`
	AvailabilityZone           string                       `xml:"AvailabilityZone,omitempty"`
	BackupRetentionPeriod      int32                        `xml:"BackupRetentionPeriod"`
	PreferredBackupWindow      string                       `xml:"PreferredBackupWindow,omitempty"`
	PreferredMaintenanceWindow string                       `xml:"PreferredMaintenanceWindow,omitempty"`
	PubliclyAccessible         bool                         `xml:"PubliclyAccessible"`
	StorageEncrypted           bool                         `xml:"StorageEncrypted"`
	DeletionProtection         bool                         `xml:"DeletionProtection"`
	VpcSecurityGroups          XMLVpcSecurityGroups         `xml:"VpcSecurityGroups"`
	DBSubnetGroup              *XMLDBSubnetGroup            `xml:"DBSubnetGroup,omitempty"`
	DBParameterGroups          *XMLDBParameterGroupStatuses `xml:"DBParameterGroups,omitempty"`
	TagList                    XMLTagList                   `xml:"TagList"`
	DBClusterIdentifier        string                       `xml:"DBClusterIdentifier,omitempty"`
	DbiResourceID              string                       `xml:"DbiResourceId"`
	AutoMinorVersionUpgrade    *bool                        `xml:"AutoMinorVersionUpgrade,omitempty"`
	PromotionTier              *int32                       `xml:"PromotionTier,omitempty"`
	CopyTagsToSnapshot         bool                         `xml:"CopyTagsToSnapshot"`
	XMLInstanceSettings
}

// XMLDBInstances is a list of XML DB instances.
type XMLDBInstances struct {
	Items []XMLDBInstance `xml:"DBInstance"`
}

// XMLEndpoint is the XML representation of an endpoint.
type XMLEndpoint struct {
	Address      string `xml:"Address"`
	Port         int32  `xml:"Port"`
	HostedZoneID string `xml:"HostedZoneId,omitempty"`
}

// XMLVpcSecurityGroups is a list of VPC security group memberships.
type XMLVpcSecurityGroups struct {
	Items []XMLVpcSecurityGroupMembership `xml:"VpcSecurityGroupMembership"`
}

// XMLVpcSecurityGroupMembership is the XML representation of a VPC security group membership.
type XMLVpcSecurityGroupMembership struct {
	VpcSecurityGroupID string `xml:"VpcSecurityGroupId"`
	Status             string `xml:"Status"`
}

// XMLDBCluster is the XML representation of a DB cluster.
type XMLDBCluster struct {
	DBClusterIdentifier string               `xml:"DBClusterIdentifier"`
	DBClusterArn        string               `xml:"DBClusterArn"`
	Engine              string               `xml:"Engine"`
	EngineVersion       string               `xml:"EngineVersion,omitempty"`
	Status              string               `xml:"Status"`
	MasterUsername      string               `xml:"MasterUsername,omitempty"`
	DatabaseName        string               `xml:"DatabaseName,omitempty"`
	Endpoint            string               `xml:"Endpoint"`
	ReaderEndpoint      string               `xml:"ReaderEndpoint"`
	Port                int32                `xml:"Port"`
	AllocatedStorage    int32                `xml:"AllocatedStorage"`
	ClusterCreateTime   string               `xml:"ClusterCreateTime"`
	MultiAZ             bool                 `xml:"MultiAZ"`
	AvailabilityZones   XMLAvailabilityZones `xml:"AvailabilityZones"`
	DBClusterMembers    XMLDBClusterMembers  `xml:"DBClusterMembers"`
	VpcSecurityGroups   XMLVpcSecurityGroups `xml:"VpcSecurityGroups"`
	StorageEncrypted    bool                 `xml:"StorageEncrypted"`
	DeletionProtection  bool                 `xml:"DeletionProtection"`
	DBSubnetGroup       string               `xml:"DBSubnetGroup,omitempty"`
	TagList             XMLTagList           `xml:"TagList"`
	EngineMode          string               `xml:"EngineMode"`
	CopyTagsToSnapshot  bool                 `xml:"CopyTagsToSnapshot"`
	DbClusterResourceID string               `xml:"DbClusterResourceId"`
	XMLClusterSettings

	DBClusterParameterGroup string `xml:"DBClusterParameterGroup,omitempty"`
}

// XMLDBClusters is a list of XML DB clusters.
type XMLDBClusters struct {
	Items []XMLDBCluster `xml:"DBCluster"`
}

// XMLAvailabilityZones is a list of availability zones.
type XMLAvailabilityZones struct {
	Items []string `xml:"AvailabilityZone"`
}

// XMLDBClusterMembers is a list of DB cluster members.
type XMLDBClusterMembers struct {
	Items []XMLDBClusterMember `xml:"DBClusterMember"`
}

// XMLDBClusterMember is the XML representation of a DB cluster member.
type XMLDBClusterMember struct {
	DBInstanceIdentifier          string `xml:"DBInstanceIdentifier"`
	IsClusterWriter               bool   `xml:"IsClusterWriter"`
	DBClusterParameterGroupStatus string `xml:"DBClusterParameterGroupStatus,omitempty"`
	PromotionTier                 *int32 `xml:"PromotionTier,omitempty"`
}

// XMLDBSnapshot is the XML representation of a DB snapshot.
type XMLDBSnapshot struct {
	DBSnapshotIdentifier string     `xml:"DBSnapshotIdentifier"`
	DBSnapshotArn        string     `xml:"DBSnapshotArn"`
	DBInstanceIdentifier string     `xml:"DBInstanceIdentifier"`
	Engine               string     `xml:"Engine"`
	EngineVersion        string     `xml:"EngineVersion,omitempty"`
	Status               string     `xml:"Status"`
	SnapshotType         string     `xml:"SnapshotType"`
	SnapshotCreateTime   string     `xml:"SnapshotCreateTime"`
	AllocatedStorage     int32      `xml:"AllocatedStorage"`
	Port                 int32      `xml:"Port"`
	AvailabilityZone     string     `xml:"AvailabilityZone,omitempty"`
	MasterUsername       string     `xml:"MasterUsername,omitempty"`
	StorageType          string     `xml:"StorageType,omitempty"`
	Encrypted            bool       `xml:"Encrypted"`
	TagList              XMLTagList `xml:"TagList"`
	DbiResourceID        string     `xml:"DbiResourceId,omitempty"`
}

// XMLErrorResponse is the XML error response.
type XMLErrorResponse struct {
	XMLName   xml.Name `xml:"ErrorResponse"`
	Error     XMLError `xml:"Error"`
	RequestID string   `xml:"RequestId"`
}

// XMLError is an XML error.
type XMLError struct {
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}
