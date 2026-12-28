package sqs

import (
	"encoding/base64"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// A receipt handle names its queue and message, so that a handle of an earlier
// receive, or of a message already deleted, is told apart from text kumo never
// issued without remembering every handle.
const (
	receiptHandleSeparator = "\n"
	receiptHandleParts     = 3
)

// newReceiptHandle returns the handle of one receive of the message.
func newReceiptHandle(queueName, messageID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join([]string{queueName, messageID, uuid.NewString()}, receiptHandleSeparator)))
}

// receiptHandleMessageID returns the message a handle issued for the queue
// names.
func receiptHandleMessageID(queueName, handle string) (string, bool) {
	decoded, err := base64.RawURLEncoding.DecodeString(handle)
	if err != nil {
		return "", false
	}

	parts := strings.Split(string(decoded), receiptHandleSeparator)
	if len(parts) != receiptHandleParts || parts[0] != queueName {
		return "", false
	}

	return parts[1], true
}

// deleteByEarlierHandle deletes the message a handle no longer current names.
// SQS accepts such a delete, and one of a message that is already gone; a FIFO
// queue keeps a message that is still there. Must be called under lock.
func (qd *QueueData) deleteByEarlierHandle(handle string) error {
	messageID, ok := receiptHandleMessageID(qd.Queue.Name, handle)
	if !ok {
		return ErrReceiptHandleInvalid
	}

	named := func(msg *Message) bool { return msg.MessageID == messageID }

	for current, msg := range qd.Inflight {
		if !named(msg) {
			continue
		}

		if qd.Queue.FifoQueue {
			return ErrReceiptHandleInvalid
		}

		delete(qd.Inflight, current)
	}

	if qd.Queue.FifoQueue && slices.ContainsFunc(qd.Messages, named) {
		return ErrReceiptHandleInvalid
	}

	qd.Messages = slices.DeleteFunc(qd.Messages, named)

	return nil
}
