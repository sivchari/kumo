package glue

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/storage"
)

// Error codes.
const (
	errEntityNotFound = "EntityNotFoundException"
	errAlreadyExists  = "AlreadyExistsException"
	errInvalidInput   = "InvalidInputException"
)

const defaultCatalogID = "default"

// Storage defines the interface for Glue storage operations.
type Storage interface {
	CreateDatabase(ctx context.Context, catalogID string, input *DatabaseInput) error
	GetDatabase(ctx context.Context, catalogID, name string) (*Database, error)
	GetDatabases(ctx context.Context, catalogID string, maxResults int32, nextToken string) ([]*Database, string, error)
	DeleteDatabase(ctx context.Context, catalogID, name string) error

	CreateTable(ctx context.Context, catalogID, databaseName string, input *TableInput) error
	GetTable(ctx context.Context, catalogID, databaseName, name string) (*Table, error)
	GetTables(ctx context.Context, catalogID, databaseName string, maxResults int32, nextToken string, opts ...GetTablesOption) ([]*Table, string, error)
	DeleteTable(ctx context.Context, catalogID, databaseName, name string) error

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
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data structures.
type MemoryStorage struct {
	mu        sync.RWMutex                 `json:"-"`
	Databases map[string]*Database         `json:"databases"` // key: databaseKey
	Tables    map[string]*Table            `json:"tables"`    // key: tableKey
	Jobs      map[string]*Job              `json:"jobs"`      // key: jobName
	JobRuns   map[string]*JobRun           `json:"jobRuns"`   // key: jobRunID
	Tags      map[string]map[string]string `json:"tags"`      // key: resourceArn -> tags
	dataDir   string
}

// NewMemoryStorage creates a new in-memory storage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		Databases: make(map[string]*Database),
		Tables:    make(map[string]*Table),
		Jobs:      make(map[string]*Job),
		JobRuns:   make(map[string]*JobRun),
		Tags:      make(map[string]map[string]string),
	}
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

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.Databases == nil {
		s.Databases = make(map[string]*Database)
	}

	if s.Tables == nil {
		s.Tables = make(map[string]*Table)
	}

	rekey(s.Databases, func(db *Database) (string, string) {
		return catalogOf(db.CatalogID) + "/" + db.Name, databaseKey(db.CatalogID, db.Name)
	})
	rekey(s.Tables, func(table *Table) (string, string) {
		plain := catalogOf(table.CatalogID) + "/" + table.DatabaseName + "/" + table.Name

		return plain, tableKey(table.CatalogID, table.DatabaseName, table.Name)
	})
	s.dropOrphanedTables()

	if s.Jobs == nil {
		s.Jobs = make(map[string]*Job)
	}

	if s.JobRuns == nil {
		s.JobRuns = make(map[string]*JobRun)
	}

	s.rekeyTagsLocked()
	s.dropOrphanedTagsLocked()

	return nil
}

// dropOrphanedTables removes the tables of databases that do not exist, while the
// caller holds the lock. DeleteDatabase used to leave them behind, where a new
// database of the same name would pick them up.
func (s *MemoryStorage) dropOrphanedTables() {
	databases := make(map[string]bool, len(s.Databases))

	for _, db := range s.Databases {
		if db != nil {
			databases[databaseKey(db.CatalogID, db.Name)] = true
		}
	}

	maps.DeleteFunc(s.Tables, func(_ string, table *Table) bool {
		return table == nil || !databases[databaseKey(table.CatalogID, table.DatabaseName)]
	})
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

// keyEscaper keeps a "/" of a name apart from the ones that join the parts of a
// key. A name with neither "/" nor "%" stays as it is.
var keyEscaper = strings.NewReplacer("%", "%25", "/", "%2F")

// catalogOf returns the catalog that catalogID names, the default one when it is
// empty.
func catalogOf(catalogID string) string {
	if catalogID == "" {
		return defaultCatalogID
	}

	return catalogID
}

func databaseKey(catalogID, name string) string {
	return keyEscaper.Replace(catalogOf(catalogID)) + "/" + keyEscaper.Replace(name)
}

func tableKey(catalogID, databaseName, tableName string) string {
	return databaseKey(catalogID, databaseName) + "/" + keyEscaper.Replace(tableName)
}

// in reports whether the table belongs to that database of the catalog.
func (t *Table) in(catalogID, databaseName string) bool {
	return catalogOf(t.CatalogID) == catalogOf(catalogID) && t.DatabaseName == databaseName
}

// rekey moves the resources that a snapshot written before names were escaped
// holds under the plain join of their names to the keys they are looked up by.
// keys returns both for a resource. Other entries stay where they are.
func rekey[T any](items map[string]*T, keys func(*T) (plain, escaped string)) {
	moved := map[string]*T{}

	for stored, item := range items {
		if item == nil {
			continue
		}

		if plain, escaped := keys(item); stored == plain && plain != escaped {
			delete(items, stored)

			moved[escaped] = item
		}
	}

	maps.Copy(items, moved)
}

// CreateDatabase creates a new database.
func (s *MemoryStorage) CreateDatabase(_ context.Context, catalogID string, input *DatabaseInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if input.Name == "" {
		return &Error{
			Code:    errInvalidInput,
			Message: "Database name is required",
		}
	}

	key := databaseKey(catalogID, input.Name)

	if _, exists := s.Databases[key]; exists {
		return &Error{
			Code:    errAlreadyExists,
			Message: fmt.Sprintf("Database %s already exists", input.Name),
		}
	}

	db := &Database{
		Name:            input.Name,
		Description:     input.Description,
		LocationURI:     input.LocationURI,
		Parameters:      input.Parameters,
		CreateTime:      time.Now(),
		CatalogID:       catalogID,
		CreateTableMode: input.CreateTableMode,
	}

	s.Databases[key] = db

	if len(input.Tags) > 0 {
		s.Tags[tagKey("database/"+input.Name)] = maps.Clone(input.Tags)
	}

	s.saveLocked()

	return nil
}

// GetDatabase retrieves a database.
func (s *MemoryStorage) GetDatabase(_ context.Context, catalogID, name string) (*Database, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key := databaseKey(catalogID, name)
	db, exists := s.Databases[key]

	if !exists {
		return nil, &Error{
			Code:    errEntityNotFound,
			Message: fmt.Sprintf("Database %s not found", name),
		}
	}

	return db, nil
}

// GetDatabases returns a page of the databases of the catalog, in name order.
func (s *MemoryStorage) GetDatabases(_ context.Context, catalogID string, maxResults int32, nextToken string) ([]*Database, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	byName := make(map[string]*Database)

	for _, db := range s.Databases {
		if catalogOf(db.CatalogID) == catalogOf(catalogID) {
			byName[db.Name] = db
		}
	}

	return pageOf(byName, "databases of "+catalogOf(catalogID), maxResults, nextToken)
}

// DeleteDatabase deletes a database.
func (s *MemoryStorage) DeleteDatabase(_ context.Context, catalogID, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := databaseKey(catalogID, name)

	if _, exists := s.Databases[key]; !exists {
		return &Error{
			Code:    errEntityNotFound,
			Message: fmt.Sprintf("Database %s not found", name),
		}
	}

	delete(s.Databases, key)

	// The tables of a database go with it.
	maps.DeleteFunc(s.Tables, func(_ string, table *Table) bool { return table.in(catalogID, name) })
	s.dropOrphanedTagsLocked()

	s.saveLocked()

	return nil
}

// CreateTable creates a new table.
func (s *MemoryStorage) CreateTable(_ context.Context, catalogID, databaseName string, input *TableInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if input.Name == "" {
		return &Error{
			Code:    errInvalidInput,
			Message: "Table name is required",
		}
	}

	dbKey := databaseKey(catalogID, databaseName)
	if _, exists := s.Databases[dbKey]; !exists {
		return &Error{
			Code:    errEntityNotFound,
			Message: fmt.Sprintf("Database %s not found", databaseName),
		}
	}

	key := tableKey(catalogID, databaseName, input.Name)

	if _, exists := s.Tables[key]; exists {
		return &Error{
			Code:    errAlreadyExists,
			Message: fmt.Sprintf("Table %s already exists", input.Name),
		}
	}

	now := time.Now()
	table := &Table{
		Name:              input.Name,
		DatabaseName:      databaseName,
		Description:       input.Description,
		Owner:             input.Owner,
		CreateTime:        now,
		UpdateTime:        now,
		Retention:         input.Retention,
		StorageDescriptor: input.StorageDescriptor,
		PartitionKeys:     input.PartitionKeys,
		ViewOriginalText:  input.ViewOriginalText,
		ViewExpandedText:  input.ViewExpandedText,
		TableType:         input.TableType,
		Parameters:        input.Parameters,
		CatalogID:         catalogID,
	}

	s.Tables[key] = table

	s.saveLocked()

	return nil
}

// GetTable retrieves a table.
func (s *MemoryStorage) GetTable(_ context.Context, catalogID, databaseName, name string) (*Table, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	key := tableKey(catalogID, databaseName, name)
	table, exists := s.Tables[key]

	if !exists {
		return nil, &Error{
			Code:    errEntityNotFound,
			Message: fmt.Sprintf("Table %s not found", name),
		}
	}

	return table, nil
}

// GetTables returns a page of the tables of the database that opts select, in
// name order.
func (s *MemoryStorage) GetTables(_ context.Context, catalogID, databaseName string, maxResults int32, nextToken string, opts ...GetTablesOption) ([]*Table, string, error) {
	var query tablesQuery
	for _, opt := range opts {
		opt(&query)
	}

	matches, err := nameMatcher(query.expression)
	if err != nil {
		return nil, "", err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, exists := s.Databases[databaseKey(catalogID, databaseName)]; !exists {
		return nil, "", &Error{
			Code:    errEntityNotFound,
			Message: fmt.Sprintf("Database %s not found", databaseName),
		}
	}

	byName := make(map[string]*Table)

	for _, table := range s.Tables {
		if table.in(catalogID, databaseName) && matches(table.Name) {
			byName[table.Name] = table
		}
	}

	list := fmt.Sprintf("tables of %s matching %q", databaseKey(catalogID, databaseName), query.expression)

	return pageOf(byName, list, maxResults, nextToken)
}

// DeleteTable deletes a table.
func (s *MemoryStorage) DeleteTable(_ context.Context, catalogID, databaseName, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := tableKey(catalogID, databaseName, name)

	if _, exists := s.Tables[key]; !exists {
		return &Error{
			Code:    errEntityNotFound,
			Message: fmt.Sprintf("Table %s not found", name),
		}
	}

	delete(s.Tables, key)
	s.dropOrphanedTagsLocked()

	s.saveLocked()

	return nil
}

// CreateJob creates a new job.
func (s *MemoryStorage) CreateJob(_ context.Context, input *CreateJobInput) (*Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if input.Name == "" {
		return nil, &Error{
			Code:    errInvalidInput,
			Message: "Job name is required",
		}
	}

	if input.Role == "" {
		return nil, &Error{
			Code:    errInvalidInput,
			Message: "Role is required",
		}
	}

	if _, exists := s.Jobs[input.Name]; exists {
		return nil, &Error{
			Code:    errAlreadyExists,
			Message: fmt.Sprintf("Job %s already exists", input.Name),
		}
	}

	now := time.Now()
	job := &Job{
		Name:                    input.Name,
		Description:             input.Description,
		Role:                    input.Role,
		Command:                 input.Command,
		DefaultArguments:        input.DefaultArguments,
		NonOverridableArguments: input.NonOverridableArguments,
		MaxRetries:              input.MaxRetries,
		AllocatedCapacity:       input.AllocatedCapacity,
		Timeout:                 input.Timeout,
		MaxCapacity:             input.MaxCapacity,
		WorkerType:              input.WorkerType,
		NumberOfWorkers:         input.NumberOfWorkers,
		GlueVersion:             input.GlueVersion,
		CreatedOn:               now,
		LastModifiedOn:          now,
		ExecutionProperty:       input.ExecutionProperty,
	}

	s.Jobs[input.Name] = job

	if len(input.Tags) > 0 {
		s.Tags["job/"+input.Name] = maps.Clone(input.Tags)
	}

	s.saveLocked()

	return job, nil
}

// DeleteJob deletes a job.
func (s *MemoryStorage) DeleteJob(_ context.Context, jobName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.Jobs[jobName]; !exists {
		return &Error{
			Code:    errEntityNotFound,
			Message: fmt.Sprintf("Job %s not found", jobName),
		}
	}

	delete(s.Jobs, jobName)
	s.dropOrphanedTagsLocked()

	s.saveLocked()

	return nil
}

// StartJobRun starts a job run.
func (s *MemoryStorage) StartJobRun(_ context.Context, input *StartJobRunInput) (*JobRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, exists := s.Jobs[input.JobName]
	if !exists {
		return nil, &Error{
			Code:    errEntityNotFound,
			Message: fmt.Sprintf("Job %s not found", input.JobName),
		}
	}

	runID := input.JobRunID
	if runID == "" {
		runID = "jr_" + uuid.New().String()
	}

	now := time.Now()
	jobRun := &JobRun{
		ID:                runID,
		Attempt:           0,
		JobName:           input.JobName,
		StartedOn:         now,
		LastModifiedOn:    now,
		JobRunState:       "RUNNING",
		Arguments:         input.Arguments,
		AllocatedCapacity: input.AllocatedCapacity,
		Timeout:           input.Timeout,
		MaxCapacity:       input.MaxCapacity,
		WorkerType:        input.WorkerType,
		NumberOfWorkers:   input.NumberOfWorkers,
		GlueVersion:       job.GlueVersion,
	}

	s.JobRuns[runID] = jobRun

	s.saveLocked()

	return jobRun, nil
}

// GetTags returns the tags for a resource.
func (s *MemoryStorage) GetTags(_ context.Context, resourceArn string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if err := s.checkResourceLocked(resourceArn); err != nil {
		return nil, err
	}

	tags, exists := s.Tags[tagKey(resourceArn)]
	if !exists {
		return map[string]string{}, nil
	}

	// Return a copy to avoid mutation.
	result := make(map[string]string, len(tags))
	for k, v := range tags {
		result[k] = v
	}

	return result, nil
}

// TagResource adds or overwrites tags on a resource.
func (s *MemoryStorage) TagResource(_ context.Context, resourceArn string, tagsToAdd map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkResourceLocked(resourceArn); err != nil {
		return err
	}

	key := tagKey(resourceArn)
	if s.Tags[key] == nil {
		s.Tags[key] = make(map[string]string)
	}

	for k, v := range tagsToAdd {
		s.Tags[key][k] = v
	}

	s.saveLocked()

	return nil
}

// UntagResource removes tags from a resource.
func (s *MemoryStorage) UntagResource(_ context.Context, resourceArn string, tagsToRemove []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.checkResourceLocked(resourceArn); err != nil {
		return err
	}

	tags, exists := s.Tags[tagKey(resourceArn)]
	if !exists {
		return nil
	}

	for _, key := range tagsToRemove {
		delete(tags, key)
	}

	s.saveLocked()

	return nil
}
