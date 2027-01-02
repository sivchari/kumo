package kinesis

import (
	"context"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"time"
)

const (
	uniformScaling = "UNIFORM_SCALING"

	// boundarySlack is how far apart two hash keys may be and still count as the
	// same boundary. Equal ranges of different shard counts differ by a few keys,
	// as each is rounded down.
	boundarySlack = 1 << 20
)

// open reports whether the shard still takes records. A shard that was split
// or merged is closed and keeps the records it has.
func (s *Shard) open() bool {
	return s.SequenceNumberRange.EndingSequenceNumber == nil
}

// hashKeys returns the first and last hash key of the shard.
func (s *Shard) hashKeys() (*big.Int, *big.Int) {
	start, _ := new(big.Int).SetString(s.HashKeyRange.StartingHashKey, 10)
	end, _ := new(big.Int).SetString(s.HashKeyRange.EndingHashKey, 10)

	return start, end
}

// openShards returns the open shards of the stream in the order of their hash
// key ranges.
func (sd *StreamData) openShards() []*Shard {
	var open []*Shard

	for _, data := range sd.Shards {
		if data.Shard.open() {
			open = append(open, data.Shard)
		}
	}

	slices.SortFunc(open, func(a, b *Shard) int {
		first, _ := a.hashKeys()
		second, _ := b.hashKeys()

		return first.Cmp(second)
	})

	return open
}

// addShard adds an open shard that covers the hash keys from start to end and
// names the shards it comes from, and returns its ID. Shards are never removed,
// so an ID is never used again.
func (s *MemoryStorage) addShard(sd *StreamData, start, end *big.Int, parent, adjacent string) string {
	shard := s.newShard(len(sd.Shards), HashKeyRange{StartingHashKey: start.String(), EndingHashKey: end.String()})
	shard.Shard.ParentShardID, shard.Shard.AdjacentParentShardID = parent, adjacent
	sd.Shards[shard.Shard.ShardID] = shard

	return shard.Shard.ShardID
}

// closeShard ends the shard after the last sequence number issued to it.
func (s *MemoryStorage) closeShard(shard *Shard, now time.Time) {
	ending := s.nextSequenceNumber(shardKey(shard))
	shard.SequenceNumberRange.EndingSequenceNumber = &ending
	shard.ClosedAt = now
}

// split replaces the shard by two, the second of which starts at the hash key
// at.
func (s *MemoryStorage) split(sd *StreamData, shard *Shard, at *big.Int) {
	start, end := shard.hashKeys()
	s.closeShard(shard, time.Now())
	s.addShard(sd, start, new(big.Int).Sub(at, big.NewInt(1)), shard.ShardID, "")
	s.addShard(sd, at, end, shard.ShardID, "")
}

// merge replaces two adjacent shards by one and returns it.
func (s *MemoryStorage) merge(sd *StreamData, shard, adjacent *Shard) *Shard {
	start, end := shard.hashKeys()
	otherStart, otherEnd := adjacent.hashKeys()

	if otherStart.Cmp(start) < 0 {
		start = otherStart
	}

	if otherEnd.Cmp(end) > 0 {
		end = otherEnd
	}

	now := time.Now()
	s.closeShard(shard, now)
	s.closeShard(adjacent, now)

	return sd.Shards[s.addShard(sd, start, end, shard.ShardID, adjacent.ShardID)].Shard
}

// countShards records how many shards of the stream are open.
func (sd *StreamData) countShards() {
	var count int32

	for range sd.openShards() {
		count++
	}

	sd.Stream.ShardCount, sd.Stream.OpenShardCount = count, count
}

// checkProvisioned refuses an operation on the shards of an on-demand stream,
// which Kinesis manages itself.
func checkProvisioned(stream *Stream) error {
	if stream.mode() != streamModeOnDemand {
		return nil
	}

	return &ServiceError{
		Code:    errValidation,
		Message: "Request is invalid. Stream " + stream.StreamName + " is in On-Demand mode.",
	}
}

// mode returns the capacity mode of the stream.
func (s *Stream) mode() string {
	if s.StreamModeDetails == nil {
		return streamModeProvisioned
	}

	return s.StreamModeDetails.StreamMode
}

// openShard returns the shard of the ID if it can be split or merged.
func (sd *StreamData) openShard(shardID string) (*Shard, error) {
	data, ok := sd.Shards[shardID]
	if !ok {
		return nil, &ServiceError{Code: errResourceNotFound, Message: "Shard " + shardID + " does not exist"}
	}

	if !data.Shard.open() {
		return nil, &ServiceError{
			Code:    errInvalidArgument,
			Message: "Shard " + shardID + " has already been merged or split, and thus is not eligible for merging or splitting.",
		}
	}

	return data.Shard, nil
}

// SplitShard splits an open shard at a hash key inside its range.
func (s *MemoryStorage) SplitShard(_ context.Context, streamName, shardID, newStartingHashKey string) error {
	return s.updateStream(streamName, func(sd *StreamData) error {
		if err := checkProvisioned(sd.Stream); err != nil {
			return err
		}

		shard, err := sd.openShard(shardID)
		if err != nil {
			return err
		}

		start, end := shard.hashKeys()
		lowest := new(big.Int).Add(start, big.NewInt(1))

		at, ok := new(big.Int).SetString(newStartingHashKey, 10)
		if !ok || !isValidExplicitHashKey(newStartingHashKey) || at.Cmp(lowest) <= 0 || at.Cmp(end) >= 0 {
			return &ServiceError{
				Code: errInvalidArgument,
				Message: fmt.Sprintf("NewStartingHashKey %s is not both greater than one plus the shard's StartingHashKey %s "+
					"and less than the shard's EndingHashKey %s.", newStartingHashKey, start, end),
			}
		}

		s.split(sd, shard, at)
		sd.countShards()

		return nil
	})
}

// MergeShards merges two open shards whose hash key ranges are adjacent.
func (s *MemoryStorage) MergeShards(_ context.Context, streamName, shardID, adjacentShardID string) error {
	return s.updateStream(streamName, func(sd *StreamData) error {
		if err := checkProvisioned(sd.Stream); err != nil {
			return err
		}

		shard, err := sd.openShard(shardID)
		if err != nil {
			return err
		}

		adjacent, err := sd.openShard(adjacentShardID)
		if err != nil {
			return err
		}

		if !areAdjacent(shard, adjacent) {
			return &ServiceError{
				Code:    errInvalidArgument,
				Message: "Shards " + shardID + " and " + adjacentShardID + " are not an adjacent pair of shards eligible for merging",
			}
		}

		s.merge(sd, shard, adjacent)
		sd.countShards()

		return nil
	})
}

func areAdjacent(a, b *Shard) bool {
	aStart, aEnd := a.hashKeys()
	bStart, bEnd := b.hashKeys()
	one := big.NewInt(1)

	return new(big.Int).Add(aEnd, one).Cmp(bStart) == 0 || new(big.Int).Add(bEnd, one).Cmp(aStart) == 0
}

// UpdateShardCount reshards the stream into target shards of equal size and
// returns the number it had. As on AWS it does so by splits and merges, which
// can leave shards that were open for a moment only.
func (s *MemoryStorage) UpdateShardCount(_ context.Context, streamName string, target int32) (int32, error) {
	var current int32

	err := s.updateStream(streamName, func(sd *StreamData) error {
		if err := checkProvisioned(sd.Stream); err != nil {
			return err
		}

		current = sd.Stream.OpenShardCount
		if err := checkShardCountTarget(current, target); err != nil {
			return err
		}

		s.reshard(sd, target)
		sd.countShards()

		return nil
	})

	return current, err
}

// checkShardCountTarget refuses a target above double or below half of the
// current shard count.
func checkShardCountTarget(current, target int32) error {
	var message string

	switch {
	case target < 1:
		return &ServiceError{Code: errValidation, Message: "TargetShardCount must be at least 1"}
	case int64(target) > 2*int64(current):
		message = "UpdateShardCount cannot scale up over double your current open shard count."
	case 2*int64(target) < int64(current):
		message = "UpdateShardCount cannot scale down below half your current open shard count."
	default:
		return nil
	}

	return &ServiceError{
		Code:    errInvalidArgument,
		Message: fmt.Sprintf("%s Current open shard count: %d Target shard count: %d", message, current, target),
	}
}

// reshard splits the open shards at the boundaries of target equal ranges, then
// merges those within each range.
func (s *MemoryStorage) reshard(sd *StreamData, target int32) {
	ranges := calculateHashKeyRanges(target)
	boundaries := make([]*big.Int, 0, len(ranges))

	for _, r := range ranges {
		boundary, _ := new(big.Int).SetString(r.StartingHashKey, 10)
		boundaries = append(boundaries, s.splitAt(sd, boundary))
	}

	for i, start := range boundaries {
		var next *big.Int
		if i+1 < len(boundaries) {
			next = boundaries[i+1]
		}

		s.mergeRange(sd, start, next)
	}
}

// splitAt makes a shard start at the boundary, and returns the hash key that
// one starts at.
func (s *MemoryStorage) splitAt(sd *StreamData, boundary *big.Int) *big.Int {
	slack := big.NewInt(boundarySlack)

	for _, shard := range sd.openShards() {
		start, end := shard.hashKeys()
		if new(big.Int).Abs(new(big.Int).Sub(start, boundary)).Cmp(slack) <= 0 {
			return start
		}

		if boundary.Cmp(start) > 0 && boundary.Cmp(end) <= 0 {
			s.split(sd, shard, boundary)

			break
		}
	}

	return boundary
}

// mergeRange merges the open shards that start at from or above and below to,
// which is nil for the last range.
func (s *MemoryStorage) mergeRange(sd *StreamData, from, to *big.Int) {
	var merged *Shard

	for _, shard := range sd.openShards() {
		start, _ := shard.hashKeys()
		if start.Cmp(from) < 0 || (to != nil && start.Cmp(to) >= 0) {
			continue
		}

		if merged == nil {
			merged = shard

			continue
		}

		merged = s.merge(sd, merged, shard)
	}
}

// SplitShard handles the SplitShard API.
func (s *Service) SplitShard(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.splitShard)
}

func (s *Service) splitShard(ctx context.Context, req *SplitShardRequest) (*EmptyResponse, error) {
	name, err := resolveStreamName(req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	return done(s.storage.SplitShard(ctx, name, req.ShardToSplit, req.NewStartingHashKey))
}

// MergeShards handles the MergeShards API.
func (s *Service) MergeShards(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.mergeShards)
}

func (s *Service) mergeShards(ctx context.Context, req *MergeShardsRequest) (*EmptyResponse, error) {
	name, err := resolveStreamName(req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	return done(s.storage.MergeShards(ctx, name, req.ShardToMerge, req.AdjacentShardToMerge))
}

// UpdateShardCount handles the UpdateShardCount API.
func (s *Service) UpdateShardCount(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.updateShardCount)
}

func (s *Service) updateShardCount(ctx context.Context, req *UpdateShardCountRequest) (*UpdateShardCountResponse, error) {
	stream, err := s.requestedStream(ctx, req.StreamName, req.StreamARN)
	if err != nil {
		return nil, err
	}

	if req.ScalingType != uniformScaling {
		return nil, &ServiceError{Code: errValidation, Message: "ScalingType must be " + uniformScaling}
	}

	current, err := s.storage.UpdateShardCount(ctx, stream.StreamName, req.TargetShardCount)
	if err != nil {
		return nil, fmt.Errorf("failed to update shard count: %w", err)
	}

	return &UpdateShardCountResponse{
		StreamName:        stream.StreamName,
		StreamARN:         stream.StreamARN,
		CurrentShardCount: current,
		TargetShardCount:  req.TargetShardCount,
	}, nil
}
