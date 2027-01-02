package lambda

import (
	"maps"
	"time"
)

// The places in a stream that a mapping can start reading from.
const (
	startingTrimHorizon = "TRIM_HORIZON"
	startingLatest      = "LATEST"
	startingAtTimestamp = "AT_TIMESTAMP"
)

// streamCheckpoint is how far a mapping has read its stream.
type streamCheckpoint struct {
	// Since is when the mapping was created, which is where LATEST starts.
	Since time.Time `json:"since"`
	// StreamCreatedAt tells the stream from a later one of the same name.
	StreamCreatedAt time.Time                  `json:"streamCreatedAt,omitzero"`
	Shards          map[string]shardCheckpoint `json:"shards,omitempty"`
}

// shardCheckpoint is how far a mapping has read a shard.
type shardCheckpoint struct {
	SequenceNumber string `json:"sequenceNumber,omitempty"`
	// Done is set once a closed shard has been read to its end.
	Done bool `json:"done,omitempty"`
}

// readsKinesis reports whether the mapping is one that kumo polls.
func (m *EventSourceMapping) readsKinesis() bool {
	return m.sourceKind() == kinesisSource
}

// checkStartingPosition refuses a Kinesis mapping that does not say where to
// start reading in a way Lambda takes.
func (m *EventSourceMapping) checkStartingPosition() error {
	if !m.readsKinesis() {
		return nil
	}

	timestamp := m.StartingPositionTimestamp

	switch m.StartingPosition {
	case startingTrimHorizon, startingLatest:
		if timestamp != 0 {
			return invalidSetting("StartingPositionTimestamp is only valid with %s", startingAtTimestamp)
		}
	case startingAtTimestamp:
		if timestamp <= 0 {
			return invalidSetting("StartingPositionTimestamp is required with %s", startingAtTimestamp)
		}

		if timestamp > toUnixTimestamp(time.Now()) {
			return invalidSetting("StartingPositionTimestamp cannot be in the future")
		}
	default:
		return invalidSetting("StartingPosition must be %s, %s or %s",
			startingTrimHorizon, startingLatest, startingAtTimestamp)
	}

	return nil
}

// streamMappings returns the enabled mappings that kumo polls.
func (s *MemoryStorage) streamMappings() []*EventSourceMapping {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var mappings []*EventSourceMapping

	for _, m := range s.EventSourceMappings {
		if m.Enabled != nil && *m.Enabled && m.readsKinesis() {
			mappings = append(mappings, m.clone())
		}
	}

	return mappings
}

// streamProgress returns how far the mapping has read the stream created at
// streamCreatedAt. What was read of an earlier stream of that name is forgotten.
func (s *MemoryStorage) streamProgress(uuid string, streamCreatedAt time.Time) streamCheckpoint {
	s.mu.Lock()
	defer s.mu.Unlock()

	progress, ok := s.StreamCheckpoints[uuid]
	if !ok {
		// For a mapping saved by an earlier version, LATEST means from now.
		progress = &streamCheckpoint{Since: time.Now()}
	}

	if !ok || !progress.StreamCreatedAt.Equal(streamCreatedAt) {
		if !progress.StreamCreatedAt.IsZero() {
			progress.Shards = nil
		}

		progress.StreamCreatedAt = streamCreatedAt

		if _, exists := s.EventSourceMappings[uuid]; exists {
			s.StreamCheckpoints[uuid] = progress
			s.saveLocked()
		}
	}

	found := *progress
	found.Shards = maps.Clone(progress.Shards)

	return found
}

// shardProgress returns how far the mapping has read a shard, and false if
// nothing is kept for the mapping, as when it was deleted.
func (s *MemoryStorage) shardProgress(uuid, shardID string) (shardCheckpoint, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	progress, ok := s.StreamCheckpoints[uuid]
	if !ok {
		return shardCheckpoint{}, false
	}

	return progress.Shards[shardID], true
}

// saveShardProgress records how far the mapping has read a shard, unless the
// mapping is gone.
func (s *MemoryStorage) saveShardProgress(uuid, shardID string, shard shardCheckpoint) {
	s.mu.Lock()
	defer s.mu.Unlock()

	progress, ok := s.StreamCheckpoints[uuid]
	if !ok {
		return
	}

	if progress.Shards == nil {
		progress.Shards = map[string]shardCheckpoint{}
	}

	progress.Shards[shardID] = shard

	s.saveLocked()
}

// setProcessingResult records the result of the latest processing of a mapping.
func (s *MemoryStorage) setProcessingResult(uuid, result string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	m, ok := s.EventSourceMappings[uuid]
	if !ok || m.LastProcessingResult == result {
		return
	}

	updated := *m
	updated.LastProcessingResult = result
	s.EventSourceMappings[uuid] = &updated

	s.saveLocked()
}
