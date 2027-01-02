package kinesis

import (
	"context"
	"net/http"
)

// The encryption types of a stream and of the records put to it.
const (
	encryptionNone = "NONE"
	encryptionKMS  = "KMS"

	maxKeyIDLength = 2048
)

// StartStreamEncryption encrypts the records that are put to a stream from now
// on. kumo keeps the key's ID and does not encrypt.
func (s *MemoryStorage) StartStreamEncryption(_ context.Context, streamName, keyID string) error {
	return s.updateStream(streamName, func(sd *StreamData) error {
		sd.Stream.EncryptionType, sd.Stream.KeyID = encryptionKMS, keyID

		return nil
	})
}

// StopStreamEncryption stops encrypting the records put to a stream. Those that
// were put before keep their encryption type.
func (s *MemoryStorage) StopStreamEncryption(_ context.Context, streamName string) error {
	return s.updateStream(streamName, func(sd *StreamData) error {
		sd.Stream.EncryptionType, sd.Stream.KeyID = encryptionNone, ""

		return nil
	})
}

// StartStreamEncryption handles the StartStreamEncryption API.
func (s *Service) StartStreamEncryption(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.startStreamEncryption)
}

func (s *Service) startStreamEncryption(ctx context.Context, req *StreamEncryptionRequest) (*EmptyResponse, error) {
	name, err := checkEncryptionRequest(req)
	if err != nil {
		return nil, err
	}

	return done(s.storage.StartStreamEncryption(ctx, name, req.KeyID))
}

// StopStreamEncryption handles the StopStreamEncryption API.
func (s *Service) StopStreamEncryption(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.stopStreamEncryption)
}

func (s *Service) stopStreamEncryption(ctx context.Context, req *StreamEncryptionRequest) (*EmptyResponse, error) {
	name, err := checkEncryptionRequest(req)
	if err != nil {
		return nil, err
	}

	return done(s.storage.StopStreamEncryption(ctx, name))
}

// checkEncryptionRequest returns the name of the stream of a request that names
// the KMS type and a key.
func checkEncryptionRequest(req *StreamEncryptionRequest) (string, error) {
	if req.EncryptionType != encryptionKMS {
		return "", &ServiceError{Code: errInvalidArgument, Message: "EncryptionType must be " + encryptionKMS}
	}

	if req.KeyID == "" || len(req.KeyID) > maxKeyIDLength {
		return "", &ServiceError{Code: errValidation, Message: "Invalid KeyId"}
	}

	return resolveStreamName(req.StreamName, req.StreamARN)
}
