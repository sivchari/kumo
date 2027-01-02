package lambda

import (
	"context"
	"strings"
)

// ImageResolver gives the digest of a container image that a registry of kumo
// holds.
type ImageResolver interface {
	// ResolveImage returns the digest, in hexadecimal, of the image that the
	// URI names by tag, and false for an image that the registry does not hold.
	ResolveImage(ctx context.Context, uri string) (string, bool)
}

// SetImageResolver sets where the digests of container images come from.
func (s *Service) SetImageResolver(images ImageResolver) {
	s.images = images
}

// imageDigest returns the digest that a registry holds for the image at uri,
// and "" for an image that none holds or that the URI names by digest.
func (s *Service) imageDigest(ctx context.Context, uri string) string {
	if s.images == nil || uri == "" || strings.Contains(uri, digestSeparator) {
		return ""
	}

	digest, ok := s.images.ResolveImage(ctx, uri)
	if !ok {
		return ""
	}

	return digest
}
