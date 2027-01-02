package ecr

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// maxAcceptedMediaTypes is the most acceptedMediaTypes that BatchGetImage takes.
const maxAcceptedMediaTypes = 100

// maxRepositoryNames is the most repositoryNames that DescribeRepositories takes.
const maxRepositoryNames = 100

// actionCreateRepository is the one action whose repository is yet to exist.
const actionCreateRepository = "CreateRepository"

// handlerFunc is a type alias for handler functions.
type handlerFunc func(http.ResponseWriter, *http.Request)

// getActionHandlers returns a map of action names to handler functions.
func (s *Service) getActionHandlers() map[string]handlerFunc {
	return map[string]handlerFunc{
		actionCreateRepository:  s.CreateRepository,
		"DeleteRepository":      s.DeleteRepository,
		"DescribeRepositories":  s.DescribeRepositories,
		"PutImageTagMutability": s.PutImageTagMutability,
		"ListImages":            s.ListImages,
		"DescribeImages":        s.DescribeImages,
		"PutImage":              s.PutImage,
		"BatchGetImage":         s.BatchGetImage,
		"BatchDeleteImage":      s.BatchDeleteImage,
		"GetAuthorizationToken": s.GetAuthorizationToken,
		"PutLifecyclePolicy":    s.PutLifecyclePolicy,
		"GetLifecyclePolicy":    s.GetLifecyclePolicy,
		"DeleteLifecyclePolicy": s.DeleteLifecyclePolicy,
		"ListTagsForResource":   s.ListTagsForResource,
		"TagResource":           s.TagResource,
		"UntagResource":         s.UntagResource,

		"PutImageScanningConfiguration": s.PutImageScanningConfiguration,
		"SetRepositoryPolicy":           s.SetRepositoryPolicy,
		"GetRepositoryPolicy":           s.GetRepositoryPolicy,
		"DeleteRepositoryPolicy":        s.DeleteRepositoryPolicy,
		"StartLifecyclePolicyPreview":   s.StartLifecyclePolicyPreview,
		"GetLifecyclePolicyPreview":     s.GetLifecyclePolicyPreview,
		"DescribeRegistry":              s.DescribeRegistry,
		"GetRegistryPolicy":             s.GetRegistryPolicy,
		"PutRegistryPolicy":             s.PutRegistryPolicy,
		"DeleteRegistryPolicy":          s.DeleteRegistryPolicy,
	}
}

// DispatchAction dispatches the request to the appropriate handler.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	action := strings.TrimPrefix(target, s.TargetPrefix()+".")

	handler, ok := s.getActionHandlers()[action]
	if !ok {
		writeError(w, "UnknownOperationException",
			"The action "+action+" is not valid for this endpoint.", http.StatusNotFound)

		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := s.checkRegistryID(r.Context(), action, body); err != nil {
		handleError(w, err)

		return
	}

	r.Body = io.NopCloser(bytes.NewReader(body))
	handler(w, r)
}

// CreateRepository handles the CreateRepository API.
func (s *Service) CreateRepository(w http.ResponseWriter, r *http.Request) {
	var req CreateRepositoryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	repo, err := s.storage.CreateRepository(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &CreateRepositoryResponse{
		Repository: toRepositoryOutput(repo),
	}

	writeResponse(w, resp)
}

// DeleteRepository handles the DeleteRepository API.
func (s *Service) DeleteRepository(w http.ResponseWriter, r *http.Request) {
	var req DeleteRepositoryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	repo, err := s.storage.DeleteRepository(r.Context(), req.RepositoryName, req.Force)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &DeleteRepositoryResponse{
		Repository: toRepositoryOutput(repo),
	}

	writeResponse(w, resp)
}

// PutImageTagMutability handles the PutImageTagMutability API.
func (s *Service) PutImageTagMutability(w http.ResponseWriter, r *http.Request) {
	var req PutImageTagMutabilityRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	repo, err := s.storage.PutImageTagMutability(r.Context(), req.RepositoryName,
		req.ImageTagMutability, req.ImageTagMutabilityExclusionFilters)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &PutImageTagMutabilityResponse{
		RegistryID:                         repo.RegistryID,
		RepositoryName:                     repo.RepositoryName,
		ImageTagMutability:                 repo.ImageTagMutability,
		ImageTagMutabilityExclusionFilters: repo.ImageTagMutabilityExclusionFilters,
	})
}

// DescribeRepositories handles the DescribeRepositories API.
func (s *Service) DescribeRepositories(w http.ResponseWriter, r *http.Request) {
	var req DescribeRepositoriesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	maxResults, ok := pageSize(w, req.MaxResults)
	if !ok {
		return
	}

	if req.RepositoryNames != nil &&
		(len(req.RepositoryNames) == 0 || len(req.RepositoryNames) > maxRepositoryNames) {
		writeError(w, errInvalidParameter,
			fmt.Sprintf("repositoryNames must hold between 1 and %d names", maxRepositoryNames), http.StatusBadRequest)

		return
	}

	if len(req.RepositoryNames) > 0 && (req.MaxResults != nil || req.NextToken != "") {
		writeError(w, errInvalidParameter,
			"maxResults and nextToken cannot be used with repositoryNames", http.StatusBadRequest)

		return
	}

	repos, nextToken, err := s.storage.DescribeRepositories(r.Context(), req.RepositoryNames, maxResults, req.NextToken)
	if err != nil {
		handleError(w, err)

		return
	}

	// Another registry holds none of these repositories.
	repos = slices.DeleteFunc(repos, func(repo *Repository) bool {
		return req.RegistryID != "" && repo.RegistryID != req.RegistryID
	})

	outputs := make([]RepositoryOutput, len(repos))

	for i, repo := range repos {
		outputs[i] = *toRepositoryOutput(repo)
	}

	resp := &DescribeRepositoriesResponse{
		Repositories: outputs,
		NextToken:    nextToken,
	}

	writeResponse(w, resp)
}

// ListImages handles the ListImages API.
func (s *Service) ListImages(w http.ResponseWriter, r *http.Request) {
	var req ListImagesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	maxResults, ok := pageSize(w, req.MaxResults)
	if !ok {
		return
	}

	var filters []ListImagesFilter
	if req.Filter != nil {
		filters = append(filters, *req.Filter)
	}

	imageIDs, nextToken, err := s.storage.ListImages(r.Context(), req.RepositoryName, maxResults, req.NextToken, filters...)
	if err != nil {
		handleError(w, err)

		return
	}

	ids := make([]ImageIdentifier, len(imageIDs))

	for i, id := range imageIDs {
		ids[i] = *id
	}

	resp := &ListImagesResponse{
		ImageIDs:  ids,
		NextToken: nextToken,
	}

	writeResponse(w, resp)
}

// PutImage handles the PutImage API.
func (s *Service) PutImage(w http.ResponseWriter, r *http.Request) {
	var req PutImageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := errors.Join(checkManifest(req.ImageManifest), checkImageTag(req.ImageTag)); err != nil {
		handleError(w, err)

		return
	}

	if req.ImageDigest != "" && req.ImageDigest != calculateDigest(req.ImageManifest) {
		writeError(w, errImageDigestDoesNotMatch,
			fmt.Sprintf("The image digest '%s' does not match the digest of the manifest", req.ImageDigest),
			http.StatusBadRequest)

		return
	}

	img, err := s.storage.PutImage(r.Context(), req.RepositoryName, req.ImageManifest, req.ImageTag,
		req.ImageManifestMediaType)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &PutImageResponse{
		Image: toImageOutput(img),
	}

	writeResponse(w, resp)
}

// BatchGetImage handles the BatchGetImage API.
func (s *Service) BatchGetImage(w http.ResponseWriter, r *http.Request) {
	var req BatchGetImageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if !checkImageIDCount(w, req.ImageIDs) {
		return
	}

	// The accepted types only have a count to check: kumo returns each manifest
	// as it was pushed and converts none.
	if req.AcceptedMediaTypes != nil &&
		(len(req.AcceptedMediaTypes) == 0 || len(req.AcceptedMediaTypes) > maxAcceptedMediaTypes) {
		writeError(w, errInvalidParameter,
			fmt.Sprintf("acceptedMediaTypes must hold between 1 and %d media types", maxAcceptedMediaTypes),
			http.StatusBadRequest)

		return
	}

	images, failures, err := s.storage.BatchGetImage(r.Context(), req.RepositoryName, req.ImageIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	outputs := make([]ImageOutput, len(images))

	for i, img := range images {
		outputs[i] = *toImageOutput(img)
	}

	resp := &BatchGetImageResponse{
		Images:   outputs,
		Failures: failures,
	}

	writeResponse(w, resp)
}

// BatchDeleteImage handles the BatchDeleteImage API.
func (s *Service) BatchDeleteImage(w http.ResponseWriter, r *http.Request) {
	var req BatchDeleteImageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if !checkImageIDCount(w, req.ImageIDs) {
		return
	}

	deleted, failures, err := s.storage.BatchDeleteImage(r.Context(), req.RepositoryName, req.ImageIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &BatchDeleteImageResponse{
		ImageIDs: deleted,
		Failures: failures,
	}

	writeResponse(w, resp)
}

// checkImageIDCount writes the error of a count of imageIds out of range and
// reports whether the count is in it.
func checkImageIDCount(w http.ResponseWriter, ids []ImageIdentifier) bool {
	if len(ids) == 0 || len(ids) > maxImageIDs {
		writeError(w, errInvalidParameter, fmt.Sprintf(msgImageIDCount, maxImageIDs), http.StatusBadRequest)

		return false
	}

	return true
}

// GetAuthorizationToken handles the GetAuthorizationToken API.
func (s *Service) GetAuthorizationToken(w http.ResponseWriter, r *http.Request) {
	var req GetAuthorizationTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	authData, err := s.storage.GetAuthorizationToken(r.Context())
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &GetAuthorizationTokenResponse{
		AuthorizationData: authData,
	}

	writeResponse(w, resp)
}

// toRepositoryOutput converts a Repository to RepositoryOutput.
func toRepositoryOutput(repo *Repository) *RepositoryOutput {
	return &RepositoryOutput{
		RepositoryArn:              repo.RepositoryArn,
		RegistryID:                 repo.RegistryID,
		RepositoryName:             repo.RepositoryName,
		RepositoryURI:              repo.RepositoryURI,
		CreatedAt:                  epochSeconds(repo.CreatedAt),
		ImageTagMutability:         repo.ImageTagMutability,
		ImageScanningConfiguration: repo.ImageScanningConfiguration,
		EncryptionConfiguration:    repo.EncryptionConfiguration,

		ImageTagMutabilityExclusionFilters: repo.ImageTagMutabilityExclusionFilters,
	}
}

// toImageOutput converts an Image to ImageOutput.
func toImageOutput(img *Image) *ImageOutput {
	manifest := parseManifest(img.ImageManifest)

	return &ImageOutput{
		RegistryID:             img.RegistryID,
		RepositoryName:         img.RepositoryName,
		ImageID:                img.ImageID,
		ImageManifest:          img.ImageManifest,
		ImageManifestMediaType: img.mediaType(&manifest),
	}
}

// PutLifecyclePolicy handles the PutLifecyclePolicy API.
func (s *Service) PutLifecyclePolicy(w http.ResponseWriter, r *http.Request) {
	var req PutLifecyclePolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if req.RepositoryName == "" || req.LifecyclePolicyText == "" {
		writeError(w, "ValidationException", "repositoryName and lifecyclePolicyText are required", http.StatusBadRequest)

		return
	}

	// ECR validates a request before it looks up what the request names.
	if _, err := parseLifecyclePolicy(req.LifecyclePolicyText); err != nil {
		handleError(w, err)

		return
	}

	repo, err := s.storage.Repository(r.Context(), req.RepositoryName)
	if err != nil {
		handleError(w, err)

		return
	}

	stored, err := s.storage.PutLifecyclePolicy(r.Context(), req.RepositoryName, req.LifecyclePolicyText)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &PutLifecyclePolicyResponse{
		RegistryID:          repo.RegistryID,
		RepositoryName:      req.RepositoryName,
		LifecyclePolicyText: stored,
	})
}

// GetLifecyclePolicy handles the GetLifecyclePolicy API.
func (s *Service) GetLifecyclePolicy(w http.ResponseWriter, r *http.Request) {
	var req GetLifecyclePolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if req.RepositoryName == "" {
		writeError(w, "ValidationException", "repositoryName is required", http.StatusBadRequest)

		return
	}

	repo, err := s.storage.Repository(r.Context(), req.RepositoryName)
	if err != nil {
		handleError(w, err)

		return
	}

	policy, at, err := s.storage.GetLifecyclePolicy(r.Context(), req.RepositoryName)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &GetLifecyclePolicyResponse{
		RegistryID:          repo.RegistryID,
		RepositoryName:      req.RepositoryName,
		LifecyclePolicyText: policy,
		LastEvaluatedAt:     epochSeconds(at),
	})
}

// DeleteLifecyclePolicy handles the DeleteLifecyclePolicy API.
func (s *Service) DeleteLifecyclePolicy(w http.ResponseWriter, r *http.Request) {
	var req DeleteLifecyclePolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if req.RepositoryName == "" {
		writeError(w, "ValidationException", "repositoryName is required", http.StatusBadRequest)

		return
	}

	repo, err := s.storage.Repository(r.Context(), req.RepositoryName)
	if err != nil {
		handleError(w, err)

		return
	}

	policy, at, err := s.storage.DeleteLifecyclePolicy(r.Context(), req.RepositoryName)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &DeleteLifecyclePolicyResponse{
		RegistryID:          repo.RegistryID,
		RepositoryName:      req.RepositoryName,
		LifecyclePolicyText: policy,
		LastEvaluatedAt:     epochSeconds(at),
	})
}

// epochSeconds returns a timestamp as AWS JSON writes it, in seconds since the
// epoch with milliseconds, and 0 for the zero time.
func epochSeconds(t time.Time) float64 {
	if t.IsZero() {
		return 0
	}

	return float64(t.UnixMilli()) / 1000
}

// writeResponse writes a JSON response.
func writeResponse(w http.ResponseWriter, resp any) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

// writeError writes an error response.
func writeError(w http.ResponseWriter, code, message string, status int) {
	service.WriteJSONError(w, service.ContentTypeAmzJSON11, code, message, status)
}

// handleError handles service errors.
func handleError(w http.ResponseWriter, err error) {
	var svcErr *ServiceError
	if errors.As(err, &svcErr) {
		// The API reference gives 400 for every client error, including
		// missing and existing resources.
		writeError(w, svcErr.Code, svcErr.Message, http.StatusBadRequest)

		return
	}

	writeError(w, "InternalServiceError", err.Error(), http.StatusInternalServerError)
}
