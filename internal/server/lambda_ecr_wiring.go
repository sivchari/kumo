package server

import (
	"context"
	"strings"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/ecr"
	"github.com/sivchari/kumo/internal/service/lambda"
)

// wireLambdaToECR lets Lambda take the digest of an image from the ECR
// repository that holds it.
func wireLambdaToECR(registry *service.Registry) {
	lambdaSvc, ok := registry.Get("lambda")
	if !ok {
		return
	}

	ecrSvc, ok := registry.Get("ecr")
	if !ok {
		return
	}

	lambdaTyped, ok := lambdaSvc.(*lambda.Service)
	if !ok {
		return
	}

	ecrTyped, ok := ecrSvc.(*ecr.Service)
	if !ok {
		return
	}

	lambdaTyped.SetImageResolver(&ecrImageResolver{storage: ecrTyped.Storage()})
}

// ecrImageResolver adapts the ECR storage to the lambda.ImageResolver
// interface.
type ecrImageResolver struct {
	storage ecr.Storage
}

// ResolveImage returns the digest of the image that the URI names by tag, or by
// latest without one, if a repository with that URI holds it.
func (r *ecrImageResolver) ResolveImage(ctx context.Context, uri string) (string, bool) {
	repositoryURI, tag := uri, "latest"
	// A colon before the last slash is that of a registry port.
	if i := strings.LastIndex(uri, ":"); i > strings.LastIndex(uri, "/") {
		repositoryURI, tag = uri[:i], uri[i+1:]
	}

	_, name, _ := strings.Cut(repositoryURI, "/")

	repository, err := r.storage.Repository(ctx, name)
	if err != nil || repository.RepositoryURI != repositoryURI {
		return "", false
	}

	images, _, err := r.storage.BatchGetImage(ctx, name, []ecr.ImageIdentifier{{ImageTag: tag}})
	if err != nil || len(images) != 1 {
		return "", false
	}

	return strings.TrimPrefix(images[0].ImageDigest, "sha256:"), true
}
