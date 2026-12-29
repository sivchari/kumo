package route53

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/sivchari/kumo/internal/storage"
)

var (
	// ErrHostedZoneNotFound is returned when a hosted zone is not found.
	ErrHostedZoneNotFound = errors.New("hosted zone not found")
	// ErrHostedZoneAlreadyExists is returned when a hosted zone already exists.
	ErrHostedZoneAlreadyExists = errors.New("hosted zone already exists")
	// ErrHostedZoneNotEmpty is returned when trying to delete a non-empty hosted zone.
	ErrHostedZoneNotEmpty = errors.New("hosted zone is not empty")
	// ErrRecordSetNotFound is returned when a record set is not found.
	ErrRecordSetNotFound = errors.New("record set not found")
	// ErrRecordSetAlreadyExists is returned when a record set already exists.
	ErrRecordSetAlreadyExists = errors.New("record set already exists")
	// ErrInvalidInput is returned when input is invalid.
	ErrInvalidInput = errors.New("invalid input")
	// ErrChangeNotFound is returned when a change is not found.
	ErrChangeNotFound = errors.New("change not found")
	// ErrChangeAlreadyExists is returned when a change with the same ID is
	// already stored.
	ErrChangeAlreadyExists = errors.New("change already exists")
)

// Storage defines the interface for Route 53 storage operations.
type Storage interface {
	CreateHostedZone(zone *HostedZone) error
	GetHostedZone(id string) (*HostedZone, error)
	ListHostedZones() ([]*HostedZone, error)
	DeleteHostedZone(id string) error
	UpdateHostedZoneComment(id, comment string) (*HostedZone, error)
	AssociateVPC(zoneID string, vpc VPC) error
	DisassociateVPC(zoneID string, vpc VPC) error
	GetRecordSets(hostedZoneID string) ([]ResourceRecordSet, error)
	ChangeRecordSets(hostedZoneID string, changes []Change) error
	PutChange(change *ChangeInfo) error
	GetChange(id string) (*ChangeInfo, error)
	ListTagsForResource(resourceType, resourceID string) ([]Tag, error)
	ChangeTagsForResource(resourceType, resourceID string, addTags []Tag, removeKeys []string) error
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage is an in-memory implementation of Storage.
type MemoryStorage struct {
	mu          sync.RWMutex                   `json:"-"`
	HostedZones map[string]*HostedZone         `json:"hostedZones"`
	RecordSets  map[string][]ResourceRecordSet `json:"recordSets"` // key: hostedZoneID
	Changes     map[string]*ChangeInfo         `json:"changes"`    // key: bare change ID
	Tags        map[string][]Tag               `json:"tags"`       // key: "{type}/{id}"
	dataDir     string
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		HostedZones: make(map[string]*HostedZone),
		RecordSets:  make(map[string][]ResourceRecordSet),
		Changes:     make(map[string]*ChangeInfo),
		Tags:        make(map[string][]Tag),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "route53", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(s)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(s)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.HostedZones == nil {
		s.HostedZones = make(map[string]*HostedZone)
	}

	if s.RecordSets == nil {
		s.RecordSets = make(map[string][]ResourceRecordSet)
	}

	if s.Changes == nil {
		s.Changes = make(map[string]*ChangeInfo)
	}

	if s.Tags == nil {
		s.Tags = make(map[string][]Tag)
	}

	s.restoreApexRecordsLocked()

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "route53", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "route53", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateHostedZone creates a new hosted zone with its NS and SOA records. A
// private zone cannot take a VPC that has a zone of its name.
func (s *MemoryStorage) CreateHostedZone(zone *HostedZone) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.HostedZones[zone.ID]; exists {
		return ErrHostedZoneAlreadyExists
	}

	for _, other := range s.HostedZones {
		if other.CallerReference == zone.CallerReference {
			return errCallerReferenceUsed
		}
	}

	if slices.ContainsFunc(zone.VPCs, func(vpc VPC) bool { return s.vpcHasZoneLocked(vpc, zone) }) {
		return errConflictingDomain
	}

	records := apexRecords(zone.Name)
	zone.ResourceRecordSetCount = int64(len(records))
	s.HostedZones[zone.ID] = zone
	s.RecordSets[zone.ID] = records

	s.saveLocked()

	return nil
}

// GetHostedZone retrieves a hosted zone by ID.
func (s *MemoryStorage) GetHostedZone(id string) (*HostedZone, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	zone, exists := s.HostedZones[id]
	if !exists {
		return nil, ErrHostedZoneNotFound
	}

	return zone.clone(), nil
}

// clone returns a copy of the zone that later changes do not reach. The VPCs
// are replaced, never changed in place.
func (z *HostedZone) clone() *HostedZone {
	clone := *z

	return &clone
}

// isPrivate reports whether the zone is a private hosted zone.
func (z *HostedZone) isPrivate() bool {
	return z.Config.PrivateZone
}

// vpcHasZoneLocked reports whether the VPC is associated with a zone, other
// than the given one, of the same name. The caller must hold the lock.
func (s *MemoryStorage) vpcHasZoneLocked(vpc VPC, zone *HostedZone) bool {
	for id, other := range s.HostedZones {
		if id != zone.ID && equalsNormalizedDNSName(other.Name, normalizeDNSName(zone.Name)) && slices.Contains(other.VPCs, vpc) {
			return true
		}
	}

	return false
}

// AssociateVPC associates a VPC with a private hosted zone. Associating one it
// already has changes nothing.
func (s *MemoryStorage) AssociateVPC(zoneID string, vpc VPC) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	zone, exists := s.HostedZones[zoneID]

	switch {
	case !exists:
		return ErrHostedZoneNotFound
	case !zone.isPrivate():
		return errPublicZoneVPC
	case slices.Contains(zone.VPCs, vpc):
		return nil
	case s.vpcHasZoneLocked(vpc, zone):
		return errConflictingDomain
	}

	zone.VPCs = append(slices.Clip(zone.VPCs), vpc)

	s.saveLocked()

	return nil
}

// DisassociateVPC removes a VPC from a private hosted zone, which keeps at
// least one.
func (s *MemoryStorage) DisassociateVPC(zoneID string, vpc VPC) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	zone, exists := s.HostedZones[zoneID]

	switch {
	case !exists:
		return ErrHostedZoneNotFound
	case !slices.Contains(zone.VPCs, vpc):
		return errVPCNotAssociated
	case len(zone.VPCs) == 1:
		return errLastVPC
	}

	zone.VPCs = slices.DeleteFunc(slices.Clone(zone.VPCs), func(other VPC) bool { return other == vpc })

	s.saveLocked()

	return nil
}

// ListHostedZones lists all hosted zones.
func (s *MemoryStorage) ListHostedZones() ([]*HostedZone, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	zones := make([]*HostedZone, 0, len(s.HostedZones))
	for _, zone := range s.HostedZones {
		zones = append(zones, zone.clone())
	}

	return zones, nil
}

// DeleteHostedZone deletes a hosted zone.
func (s *MemoryStorage) DeleteHostedZone(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.HostedZones[id]; !exists {
		return ErrHostedZoneNotFound
	}

	for i := range s.RecordSets[id] {
		if !isApexRecord(&s.RecordSets[id][i], s.HostedZones[id].Name) {
			return ErrHostedZoneNotEmpty
		}
	}

	delete(s.HostedZones, id)
	delete(s.RecordSets, id)

	bareID := strings.TrimPrefix(id, "/hostedzone/")
	delete(s.Tags, "hostedzone/"+bareID)

	s.saveLocked()

	return nil
}

// GetRecordSets retrieves all record sets for a hosted zone.
func (s *MemoryStorage) GetRecordSets(hostedZoneID string) ([]ResourceRecordSet, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, exists := s.HostedZones[hostedZoneID]; !exists {
		return nil, ErrHostedZoneNotFound
	}

	records, ok := s.RecordSets[hostedZoneID]
	if !ok {
		return []ResourceRecordSet{}, nil
	}

	return records, nil
}

// ChangeRecordSets applies a change batch to record sets. Route 53 makes all
// or none of the changes in a batch, so they are applied to a copy of the
// zone's record sets that replaces the stored ones only if every change
// succeeds.
func (s *MemoryStorage) ChangeRecordSets(hostedZoneID string, changes []Change) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.HostedZones[hostedZoneID]; !exists {
		return ErrHostedZoneNotFound
	}

	zone := s.HostedZones[hostedZoneID]

	records, err := applyChanges(zone.Name, s.RecordSets[hostedZoneID], changes)
	if err != nil {
		return err
	}

	if err := lostApexRecord(zone.Name, s.RecordSets[hostedZoneID], records); err != nil {
		return err
	}

	s.RecordSets[hostedZoneID] = records
	zone.ResourceRecordSetCount = int64(len(records))

	s.saveLocked()

	return nil
}

// applyChanges returns the record sets that the changes leave of stored, the
// record sets of the zone of the name, without modifying stored. A record set
// is identified by its name, type and set identifier. What the record sets of a
// name must satisfy together is checked against what the whole batch leaves,
// not against each change on its own. A DELETE is not checked for what a record
// set may hold, so that whatever is stored can be deleted.
func applyChanges(zoneName string, stored []ResourceRecordSet, changes []Change) ([]ResourceRecordSet, error) {
	if err := checkRequestSize(changes); err != nil {
		return nil, err
	}

	records := slices.Clone(stored)

	var written []ResourceRecordSet

	for i := range changes {
		action := changes[i].Action

		// Route 53 treats a record name with and without the trailing dot as
		// identical and returns it fully qualified, and stores letters in
		// lower case however they are sent.
		rrset := changes[i].ResourceRecordSet
		rrset.Name = normalizeDNSName(rrset.Name)

		if action == actionCreate || action == actionUpsert {
			if err := checkRecordSet(zoneName, &rrset); err != nil {
				return nil, err
			}

			written = append(written, rrset)
		}

		var err error
		if records, err = applyChange(records, action, &rrset); err != nil {
			return nil, err
		}
	}

	for i := range written {
		if err := checkRecordSetGroup(records, &written[i]); err != nil {
			return nil, err
		}

		if err := checkCNAME(records, written[i].Name); err != nil {
			return nil, err
		}
	}

	return records, nil
}

// applyChange returns records with one change made to them, possibly in place.
func applyChange(records []ResourceRecordSet, action string, rrset *ResourceRecordSet) ([]ResourceRecordSet, error) {
	idx := findRecordSet(records, rrset)

	switch {
	case action == actionCreate && idx >= 0:
		return nil, ErrRecordSetAlreadyExists
	case action == actionDelete && idx < 0:
		return nil, ErrRecordSetNotFound
	case action == actionDelete && !hasValuesOf(rrset, &records[idx]):
		return nil, invalidChange("Tried to delete resource record set [name='%s', type='%s'] but the values provided do not match the current values",
			rrset.Name, rrset.Type)
	case action == actionDelete:
		return slices.Delete(records, idx, idx+1), nil
	case action == actionUpsert && idx >= 0:
		records[idx] = *rrset

		return records, nil
	case action == actionCreate, action == actionUpsert:
		return append(records, *rrset), nil
	}

	return nil, ErrInvalidInput
}

// findRecordSet returns the index of the record set that rrset, whose name is
// normalized, identifies, or -1.
func findRecordSet(records []ResourceRecordSet, rrset *ResourceRecordSet) int {
	return slices.IndexFunc(records, func(other ResourceRecordSet) bool {
		return other.Type == rrset.Type && other.SetIdentifier == rrset.SetIdentifier &&
			equalsNormalizedDNSName(other.Name, rrset.Name)
	})
}

// PutChange stores a new change. It returns ErrChangeAlreadyExists, leaving
// the stored change as is, when a change with the same ID exists.
func (s *MemoryStorage) PutChange(change *ChangeInfo) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := strings.TrimPrefix(change.ID, "/change/")
	if _, exists := s.Changes[id]; exists {
		return ErrChangeAlreadyExists
	}

	s.Changes[id] = change

	s.saveLocked()

	return nil
}

// GetChange retrieves a change by ID.
func (s *MemoryStorage) GetChange(id string) (*ChangeInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	c, ok := s.Changes[id]
	if !ok {
		return nil, ErrChangeNotFound
	}

	return c, nil
}

// findRecordIndex finds the index of a record set by name and type. name must
// be normalized; stored names are compared as if normalized, without
// allocating, because snapshots written before record names were normalized
// hold names as sent.
func findRecordIndex(records []ResourceRecordSet, name, recordType string) int {
	for i := range records {
		if records[i].Type == recordType && equalsNormalizedDNSName(records[i].Name, name) {
			return i
		}
	}

	return -1
}

// equalsNormalizedDNSName reports whether normalizeDNSName(stored) equals
// normalized, which must itself be normalized, without allocating.
func equalsNormalizedDNSName(stored, normalized string) bool {
	if stored == "" || normalized == "" {
		return stored == normalized
	}

	// A stored name without the trailing dot is one byte shorter than its
	// normalized form.
	want := len(stored)
	if stored[len(stored)-1] != '.' {
		want++
	}

	if want != len(normalized) {
		return false
	}

	for i := range len(stored) {
		c := stored[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}

		if c != normalized[i] {
			return false
		}
	}

	return true
}

// taggedResourceLocked returns the error for the tags of a resource that is not
// there. kumo has no health checks, so no health check or source of one is. The
// caller must hold the lock.
func (s *MemoryStorage) taggedResourceLocked(resourceType, resourceID string) error {
	switch resourceType {
	case resourceHostedZone:
		if _, exists := s.HostedZones["/hostedzone/"+resourceID]; !exists {
			return ErrHostedZoneNotFound
		}

		return nil
	case resourceHealthCheck:
		return errNoSuchHealthCheck
	case resourceHealthCheckSource:
		return errNoSuchHealthCheckSource
	}

	return invalidInput("Invalid value for resource type: %s", resourceType)
}

// ListTagsForResource returns the tags for the given resource.
func (s *MemoryStorage) ListTagsForResource(resourceType, resourceID string) ([]Tag, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if err := s.taggedResourceLocked(resourceType, resourceID); err != nil {
		return nil, err
	}

	return slices.Clone(s.Tags[resourceType+"/"+resourceID]), nil
}

// ChangeTagsForResource removes and then adds tags of the given resource. A
// change that leaves more tags than a resource takes changes nothing.
func (s *MemoryStorage) ChangeTagsForResource(resourceType, resourceID string, addTags []Tag, removeKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.taggedResourceLocked(resourceType, resourceID); err != nil {
		return err
	}

	key := resourceType + "/" + resourceID

	tags := slices.DeleteFunc(slices.Clone(s.Tags[key]), func(tag Tag) bool { return slices.Contains(removeKeys, tag.Key) })

	for _, added := range addTags {
		if i := slices.IndexFunc(tags, func(tag Tag) bool { return tag.Key == added.Key }); i >= 0 {
			tags[i] = added
		} else {
			tags = append(tags, added)
		}
	}

	if len(tags) > maxTags {
		return invalidInput("A resource cannot have more than %d tags", maxTags)
	}

	s.Tags[key] = tags

	s.saveLocked()

	return nil
}
