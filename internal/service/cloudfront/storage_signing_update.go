package cloudfront

import (
	"context"
	"fmt"
	"time"
)

// UpdatePublicKey replaces the comment of a public key, the one field
// CloudFront lets an update change. The stored key is replaced, not written to,
// since readers hold it without the lock.
func (s *MemoryStorage) UpdatePublicKey(_ context.Context, id string, cfg *PublicKeyConfig, ifMatch string) (*PublicKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.ensureSigningInit()

	stored, ok := s.signing.PublicKeys[id]
	if !ok {
		return nil, &Error{Code: errNoSuchPublicKey, Message: fmt.Sprintf("The public key %s does not exist", id)}
	}

	if err := requireIfMatch(ifMatch); err != nil {
		return nil, err
	}

	if err := checkIfMatch(stored.ETag, ifMatch); err != nil {
		return nil, err
	}

	config := *stored.PublicKeyConfig
	if cfg.CallerReference != config.CallerReference || cfg.Name != config.Name || cfg.EncodedKey != config.EncodedKey {
		return nil, &Error{Code: errCannotChangeImmutablePublicKeyFields, Message: "Only the comment of a public key can be changed."}
	}

	config.Comment = cfg.Comment
	key := *stored
	key.PublicKeyConfig, key.ETag = &config, generateETag()
	s.signing.PublicKeys[id] = &key

	s.saveLocked()

	return &key, nil
}

// UpdateKeyGroup replaces a key group's configuration. Its public keys must
// exist and its name must not be another group's.
func (s *MemoryStorage) UpdateKeyGroup(_ context.Context, id string, cfg *KeyGroupConfig, ifMatch string) (*KeyGroup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.ensureSigningInit()

	stored, ok := s.signing.KeyGroups[id]
	if !ok {
		return nil, &Error{Code: errNoSuchKeyGroup, Message: fmt.Sprintf("The key group %s does not exist", id)}
	}

	if err := requireIfMatch(ifMatch); err != nil {
		return nil, err
	}

	if err := checkIfMatch(stored.ETag, ifMatch); err != nil {
		return nil, err
	}

	if cfg.Name == "" || len(cfg.Items) == 0 {
		return nil, &Error{Code: errInvalidArgument, Message: "A key group needs a name and at least one public key."}
	}

	for _, ref := range cfg.Items {
		if _, ok := s.signing.PublicKeys[ref]; !ok {
			return nil, &Error{Code: errInvalidArgument, Message: fmt.Sprintf("The public key %s does not exist", ref)}
		}
	}

	for otherID, other := range s.signing.KeyGroups {
		if otherID != id && other.KeyGroupConfig != nil && other.KeyGroupConfig.Name == cfg.Name {
			return nil, &Error{Code: errKeyGroupAlreadyExists, Message: fmt.Sprintf("A key group named %s already exists", cfg.Name)}
		}
	}

	group := &KeyGroup{ID: id, LastModified: time.Now(), ETag: generateETag(), KeyGroupConfig: cfg}
	s.signing.KeyGroups[id] = group

	s.saveLocked()

	return group, nil
}
