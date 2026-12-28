package sqs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// deduplicationInterval is how long SQS remembers a MessageDeduplicationId.
const deduplicationInterval = 5 * time.Minute

// DeduplicationEntry holds deduplication information for FIFO queues.
// It records the message a deduplication ID admitted so that a resend can be
// answered for that message even after it has been received and deleted.
type DeduplicationEntry struct {
	MessageID      string    `json:"messageId"`
	SequenceNumber string    `json:"sequenceNumber"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

// FifoResult holds the result of FIFO validation and deduplication.
type FifoResult struct {
	SequenceNumber string `json:"sequenceNumber"`
	DedupID        string `json:"dedupId"`

	// Duplicate is the entry of the message the deduplication ID already
	// admitted within the deduplication interval, or nil for a new message.
	Duplicate *DeduplicationEntry `json:"duplicate"`

	// cacheKey is where the message's deduplication ID is remembered.
	cacheKey string
}

// validateFIFO validates FIFO queue requirements and handles deduplication.
func (qd *QueueData) validateFIFO(body, messageGroupID, messageDeduplicationID string, now time.Time) (*FifoResult, error) {
	if messageGroupID == "" {
		return nil, &QueueError{
			Code:    errCodeMissingParameter,
			Message: "The request must contain the parameter MessageGroupId",
		}
	}

	dedupID := messageDeduplicationID
	if dedupID == "" {
		if qd.Queue.ContentBasedDeduplication {
			hash := sha256.Sum256([]byte(body))
			dedupID = hex.EncodeToString(hash[:])
		} else {
			return nil, &QueueError{
				Code:    errCodeInvalidParameterValue,
				Message: "The queue should either have ContentBasedDeduplication enabled or MessageDeduplicationId provided explicitly",
			}
		}
	}

	for id, entry := range qd.DeduplicationCache {
		if now.After(entry.ExpiresAt) {
			delete(qd.DeduplicationCache, id)
		}
	}

	cacheKey := qd.deduplicationKey(messageGroupID, dedupID)

	// SQS keeps tracking a deduplication ID for the whole interval, even after
	// the message it admitted has been received and deleted.
	if entry, exists := qd.DeduplicationCache[cacheKey]; exists {
		return &FifoResult{DedupID: dedupID, Duplicate: &entry}, nil
	}

	qd.SequenceCounter++

	return &FifoResult{
		SequenceNumber: fmt.Sprintf("%d", qd.SequenceCounter),
		DedupID:        dedupID,
		cacheKey:       cacheKey,
	}, nil
}

// deduplicationKey returns the key a deduplication ID is remembered under. With
// DeduplicationScope=messageGroup the same ID in two groups is two IDs, so the
// group is part of the key; at queue scope, the default, the ID alone is.
func (qd *QueueData) deduplicationKey(messageGroupID, dedupID string) string {
	if qd.Queue.DeduplicationScope != deduplicationScopeMessageGroup {
		return dedupID
	}

	// NUL cannot occur in a group ID, so the pair never collides with another.
	return messageGroupID + "\x00" + dedupID
}

// lockedMessageGroups returns the set of MessageGroupIDs that have in-flight
// messages. Returns nil for non-FIFO queues.
func (qd *QueueData) lockedMessageGroups() map[string]struct{} {
	if !qd.Queue.FifoQueue {
		return nil
	}

	locked := make(map[string]struct{})

	for _, msg := range qd.Inflight {
		if msg.MessageGroupID != "" {
			locked[msg.MessageGroupID] = struct{}{}
		}
	}

	return locked
}

// rememberDeduplication records that cacheKey admitted msg, so that a resend
// within the deduplication interval is acknowledged and not delivered.
func (qd *QueueData) rememberDeduplication(cacheKey string, msg *Message, now time.Time) {
	qd.DeduplicationCache[cacheKey] = DeduplicationEntry{
		MessageID:      msg.MessageID,
		SequenceNumber: msg.SequenceNumber,
		ExpiresAt:      now.Add(deduplicationInterval),
	}
}
