package glue

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"sync"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/storage"
)

// Error codes.
const (
	errEntityNotFound         = "EntityNotFoundException"
	errAlreadyExists          = "AlreadyExistsException"
	errInvalidInput           = "InvalidInputException"
	errConcurrentModification = "ConcurrentModificationException"
	errResourceLimit          = "ResourceNumberLimitExceededException"
)

// snapshotFormat is the layout of the snapshots MarshalJSON writes. A snapshot
// without it was written by an earlier version and is migrated on load.
const snapshotFormat = 1

// Storage defines the interface for Glue storage operations. What it returns is
// a copy, which the caller may keep and change.
type Storage interface {
	CreateDatabase(ctx context.Context, catalogID string, input *DatabaseInput) error
	GetDatabase(ctx context.Context, catalogID, name string) (*Database, error)
	GetDatabases(ctx context.Context, catalogID string, maxResults int32, nextToken string) ([]*Database, string, error)
	UpdateDatabase(ctx context.Context, catalogID, name string, input *DatabaseInput) error
	DeleteDatabase(ctx context.Context, catalogID, name string) error

	CreateTable(ctx context.Context, catalogID, databaseName string, input *TableInput) error
	GetTable(ctx context.Context, catalogID, databaseName, name string) (*Table, error)
	GetTables(ctx context.Context, catalogID, databaseName string, maxResults int32, nextToken string, opts ...GetTablesOption) ([]*Table, string, error)
	UpdateTable(ctx context.Context, catalogID, databaseName string, input *TableInput, versionID string, skipArchive bool) error
	DeleteTable(ctx context.Context, catalogID, databaseName, name string) error

	GetTableVersion(ctx context.Context, catalogID, databaseName, tableName, versionID string) (*TableVersion, error)
	GetTableVersions(ctx context.Context, catalogID, databaseName, tableName string, maxResults int32, nextToken string) ([]*TableVersion, string, error)
	DeleteTableVersion(ctx context.Context, catalogID, databaseName, tableName, versionID string) error

	CreatePartitionIndex(ctx context.Context, catalogID, databaseName, tableName string, index PartitionIndex) error
	GetPartitionIndexes(ctx context.Context, catalogID, databaseName, tableName string) ([]PartitionIndexDescriptor, error)
	DeletePartitionIndex(ctx context.Context, catalogID, databaseName, tableName, indexName string) error

	CreatePartition(ctx context.Context, catalogID, databaseName, tableName string, input *PartitionInput) error
	GetPartition(ctx context.Context, catalogID, databaseName, tableName string, values []string) (*Partition, error)
	BatchGetPartition(ctx context.Context, catalogID, databaseName, tableName string, keys [][]string) ([]*Partition, error)
	GetPartitions(ctx context.Context, req *GetPartitionsInput) ([]*Partition, string, error)
	UpdatePartition(ctx context.Context, catalogID, databaseName, tableName string, values []string, input *PartitionInput) error
	DeletePartition(ctx context.Context, catalogID, databaseName, tableName string, values []string) error

	CreateJob(ctx context.Context, input *CreateJobInput) (*Job, error)
	DeleteJob(ctx context.Context, jobName string) error
	StartJobRun(ctx context.Context, input *StartJobRunInput) (*JobRun, error)

	GetTags(ctx context.Context, resourceArn string) (map[string]string, error)
	TagResource(ctx context.Context, resourceArn string, tagsToAdd map[string]string) error
	UntagResource(ctx context.Context, resourceArn string, tagsToRemove []string) error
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
	_ Storage          = (*MemoryStorage)(nil)
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data structures.
type MemoryStorage struct {
	mu        sync.RWMutex         `json:"-"`
	Format    int                  `json:"format"`
	Databases map[string]*Database `json:"databases"` // key: databaseKey
	Tables    map[string]*Table    `json:"tables"`    // key: tableKey
	// TableVersions holds the archived versions of a table, oldest first.
	TableVersions    map[string][]*Table         `json:"tableVersions"`    // key: tableKey
	PartitionIndexes map[string][]PartitionIndex `json:"partitionIndexes"` // key: tableKey
	// Partitions holds the partitions of a table by their valuesKey.
	Partitions map[string]map[string]*Partition `json:"partitions"` // key: tableKey
	Jobs       map[string]*Job                  `json:"jobs"`       // key: jobName
	JobRuns    map[string]*JobRun               `json:"jobRuns"`    // key: jobRunID
	Tags       map[string]map[string]string     `json:"tags"`       // key: tag key
	dataDir    string
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{Format: snapshotFormat}
	s.makeMapsLocked()

	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "glue", s)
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

	s.Format = 0

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	s.makeMapsLocked()

	if s.Format == 0 {
		s.migrateLocked()
	}

	s.Format = snapshotFormat

	return nil
}

// makeMapsLocked makes the maps that are nil.
func (s *MemoryStorage) makeMapsLocked() {
	if s.Databases == nil {
		s.Databases = make(map[string]*Database)
	}

	if s.Tables == nil {
		s.Tables = make(map[string]*Table)
	}

	if s.TableVersions == nil {
		s.TableVersions = make(map[string][]*Table)
	}

	if s.PartitionIndexes == nil {
		s.PartitionIndexes = make(map[string][]PartitionIndex)
	}

	if s.Partitions == nil {
		s.Partitions = make(map[string]map[string]*Partition)
	}

	if s.Jobs == nil {
		s.Jobs = make(map[string]*Job)
	}

	if s.JobRuns == nil {
		s.JobRuns = make(map[string]*JobRun)
	}

	if s.Tags == nil {
		s.Tags = make(map[string]map[string]string)
	}
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "glue", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "glue", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// clone returns a copy of v that shares nothing with it. It goes through JSON, as
// a snapshot does, so no field can be left out.
func clone[T any](v *T) *T {
	out := new(T)

	data, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(data, out)
	}

	if err != nil {
		// Unreachable for a value that was decoded from JSON.
		return v
	}

	return out
}

// keyEscaper keeps a "/" of a name apart from the ones that join the parts of a
// key. A name with neither "/" nor "%" stays as it is.
var keyEscaper = strings.NewReplacer("%", "%25", "/", "%2F")

// catalogOf returns the catalog that catalogID names: that of the account when it
// is empty.
func catalogOf(catalogID string) string {
	if catalogID == "" {
		return service.AccountID()
	}

	return catalogID
}

// foldName returns the name of a database or a table as the catalog keeps it.
// Glue folds these names to lower case for Hive, so a lookup ignores case.
func foldName(name string) string {
	return strings.ToLower(name)
}

func databaseKey(catalogID, name string) string {
	return keyEscaper.Replace(catalogOf(catalogID)) + "/" + keyEscaper.Replace(foldName(name))
}

func tableKey(catalogID, databaseName, tableName string) string {
	return databaseKey(catalogID, databaseName) + "/" + keyEscaper.Replace(foldName(tableName))
}

// keyOf returns the key a stored table is kept under.
func keyOf(t *Table) string {
	return tableKey(t.CatalogID, t.DatabaseName, t.Name)
}

// in reports whether the table belongs to that database of the catalog.
func (t *Table) in(catalogID, databaseName string) bool {
	return catalogOf(t.CatalogID) == catalogOf(catalogID) && t.DatabaseName == foldName(databaseName)
}

// dropOrphanedLocked removes what belongs to resources that do not exist, so a
// later resource of the same name starts without it.
func (s *MemoryStorage) dropOrphanedLocked() {
	maps.DeleteFunc(s.TableVersions, func(key string, _ []*Table) bool { return s.Tables[key] == nil })
	maps.DeleteFunc(s.PartitionIndexes, func(key string, _ []PartitionIndex) bool { return s.Tables[key] == nil })
	maps.DeleteFunc(s.Partitions, func(key string, _ map[string]*Partition) bool { return s.Tables[key] == nil })
	s.dropOrphanedTagsLocked()
}
