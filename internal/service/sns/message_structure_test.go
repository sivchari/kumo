package sns

import "testing"

// An entry a body names is what its protocol gets, even when it is empty.
func TestMessagesForStructure_EmptyEntryIsSent(t *testing.T) {
	t.Parallel()

	messages, err := messagesForStructure(`{"default":"d","sqs":""}`, messageStructureJSON)
	if err != nil {
		t.Fatal(err)
	}

	if got := messages.forProtocol(protocolSQS); got != "" {
		t.Errorf("forProtocol(%s) = %q, want the empty entry", protocolSQS, got)
	}
}
