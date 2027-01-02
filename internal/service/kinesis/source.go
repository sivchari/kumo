package kinesis

import "context"

// SourceStream returns the stream that sourceARN names, which is the ARN of a
// stream or of one of its consumers. It fails if either does not exist.
func (s *MemoryStorage) SourceStream(_ context.Context, sourceARN string) (*Stream, error) {
	ref, err := resolveResource(sourceARN)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, err := s.resourceLocked(ref); err != nil {
		return nil, err
	}

	sd, err := s.streamLocked(ref.stream)
	if err != nil {
		return nil, err
	}

	stream := *sd.Stream

	return &stream, nil
}
