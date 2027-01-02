package kinesis

import (
	"fmt"
	"sort"
	"strconv"
	"sync/atomic"
)

const (
	// A sequence number is sequenceMark, then the counter that orders it, then
	// the key of its shard, both zero padded. The mark keeps the number free of
	// leading zeros and above every number of the format before it.
	sequenceMark      = '4'
	sequenceDigits    = 20
	sequenceNumberLen = 1 + 2*sequenceDigits

	// maxLegacySequenceLen is the width of the format before it: the counter
	// alone, padded to 21 digits, which no shard could be told from.
	maxLegacySequenceLen = 21
)

// sequenceNumber is a parsed sequence number. A legacy one names no shard.
type sequenceNumber struct {
	counter uint64
	shard   uint64
	legacy  bool
}

func formatSequenceNumber(counter, shard uint64) string {
	return fmt.Sprintf("%c%0*d%0*d", sequenceMark, sequenceDigits, counter, sequenceDigits, shard)
}

// parseSequenceNumber reads a sequence number of either format.
func parseSequenceNumber(s string) (sequenceNumber, bool) {
	if len(s) == sequenceNumberLen && s[0] == sequenceMark {
		counter, counterErr := strconv.ParseUint(s[1:1+sequenceDigits], 10, 64)
		shard, shardErr := strconv.ParseUint(s[1+sequenceDigits:], 10, 64)

		return sequenceNumber{counter: counter, shard: shard}, counterErr == nil && shardErr == nil
	}

	if len(s) > maxLegacySequenceLen {
		return sequenceNumber{}, false
	}

	counter, err := strconv.ParseUint(s, 10, 64)

	return sequenceNumber{counter: counter, legacy: true}, err == nil
}

// counterOf returns the counter of a sequence number that kumo issued.
func counterOf(s string) uint64 {
	parsed, _ := parseSequenceNumber(s)

	return parsed.counter
}

// shardKey identifies a shard among all shards of all streams, a deleted and
// recreated one included: it is the counter of its starting sequence number.
func shardKey(shard *Shard) uint64 {
	return counterOf(shard.SequenceNumberRange.StartingSequenceNumber)
}

// findRecord returns the position of the first record whose counter is at least
// counter.
func findRecord(records []*Record, counter uint64) int {
	return sort.Search(len(records), func(i int) bool { return counterOf(records[i].SequenceNumber) >= counter })
}

// nextSequenceNumber issues the next sequence number of the shard.
func (s *MemoryStorage) nextSequenceNumber(shard uint64) string {
	return formatSequenceNumber(atomic.AddUint64(&s.SequenceCounter, 1), shard)
}

// checkSequenceNumberLocked returns the counter of a sequence number that
// belongs to the shard. It need not be the number of a record: the starting
// sequence number of a shard comes before its first one.
func (s *MemoryStorage) checkSequenceNumberLocked(shard *Shard, number string) (uint64, error) {
	invalid := &ServiceError{Code: errInvalidArgument, Message: "Invalid StartingSequenceNumber"}

	parsed, ok := parseSequenceNumber(number)
	if !ok {
		return 0, invalid
	}

	key := shardKey(shard)

	if parsed.legacy {
		// A number saved before the upgrade is good for every shard but those
		// that it is known not to be of.
		if parsed.counter > s.LegacySequence || s.heldElsewhereLocked(parsed.counter, key) {
			return 0, invalid
		}

		return parsed.counter, nil
	}

	if parsed.shard != key || parsed.counter < key || parsed.counter > atomic.LoadUint64(&s.SequenceCounter) {
		return 0, invalid
	}

	return parsed.counter, nil
}

// heldElsewhereLocked reports whether the counter is the start or a record of a
// shard other than the one of key.
func (s *MemoryStorage) heldElsewhereLocked(counter, key uint64) bool {
	for _, stream := range s.Streams {
		for _, data := range stream.Shards {
			other := shardKey(data.Shard)
			if other == key {
				continue
			}

			i := findRecord(data.Records, counter)
			if other == counter || (i < len(data.Records) && counterOf(data.Records[i].SequenceNumber) == counter) {
				return true
			}
		}
	}

	return false
}
