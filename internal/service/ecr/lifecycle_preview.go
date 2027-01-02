package ecr

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The statuses of a preview. kumo evaluates a policy when the preview starts,
// but answers Start as ECR does, which evaluates it afterwards.
const (
	previewInProgress = "IN_PROGRESS"
	previewComplete   = "COMPLETE"
)

// maxPreviewResults is the most results of a page of a preview.
const maxPreviewResults = 100

// previewListing scopes the tokens of GetLifecyclePolicyPreview.
const previewListing = "GetLifecyclePolicyPreview"

// matches reports whether the selection takes an image with these tags. Every
// prefix and pattern has to match a tag, which need not be the same one.
func (s *lifecycleSelection) matches(tags []string) bool {
	switch s.TagStatus {
	case ruleAny:
		return true
	case ruleUntagged:
		return len(tags) == 0
	}

	for _, prefix := range s.TagPrefixList {
		if !slices.ContainsFunc(tags, func(tag string) bool { return strings.HasPrefix(tag, prefix) }) {
			return false
		}
	}

	for _, pattern := range s.TagPatternList {
		// A * stands for any characters, and every other one for itself.
		expression := strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, `.*`)
		if !slices.ContainsFunc(tags, regexp.MustCompile("^"+expression+"$").MatchString) {
			return false
		}
	}

	return len(tags) > 0
}

// selected returns those of the images that the selection takes. kumo archives
// no image, so a rule for archived ones takes none.
func (s *lifecycleSelection) selected(images []*Image) []*Image {
	if s.StorageClass == storageClassArchive {
		return nil
	}

	return slices.DeleteFunc(slices.Clone(images), func(img *Image) bool { return !s.matches(img.Tags) })
}

// due returns those of the selected images, newest first, that are past the
// count of the rule at now. kumo records no pulls, and ECR counts an image that
// was never pulled from its push.
func (s *lifecycleSelection) due(selected []*Image, now time.Time) []*Image {
	if s.CountType == countImageCountMoreThan {
		return selected[min(s.CountNumber, len(selected)):]
	}

	return slices.DeleteFunc(slices.Clone(selected), func(img *Image) bool {
		return now.Sub(img.PushedAt).Hours()/24 <= float64(s.CountNumber)
	})
}

// evaluateLifecycle returns the images that the rules, ordered by priority,
// would act on at now. It changes nothing: kumo expires and archives no image,
// neither here nor in the background.
//
// An image that a rule selects is left alone by the rules of lower priority,
// which still count it, and one that an index which stays names is left as well.
// https://docs.aws.amazon.com/AmazonECR/latest/userguide/LifecyclePolicies.html
func (rd *repositoryData) evaluateLifecycle(rules []lifecycleRule, now time.Time) []PreviewedImage {
	images := slices.SortedFunc(maps.Values(rd.Images), compareImages)
	claimed := map[string]*lifecycleRule{}
	selectedBefore := map[string]bool{}

	for i := range rules {
		selected := rules[i].Selection.selected(images)

		for _, img := range rules[i].Selection.due(selected, now) {
			if !selectedBefore[img.ImageDigest] {
				claimed[img.ImageDigest] = &rules[i]
			}
		}

		for _, img := range selected {
			selectedBefore[img.ImageDigest] = true
		}
	}

	acted := map[string]bool{}
	for digest := range claimed {
		acted[digest] = true
	}

	rd.keepReferenced(acted)

	previewed := []PreviewedImage{}

	for _, img := range images {
		if !acted[img.ImageDigest] {
			continue
		}

		rule := claimed[img.ImageDigest]
		held := *img
		held.Tags = slices.Clone(img.Tags)
		previewed = append(previewed, PreviewedImage{
			Image:        &held,
			RulePriority: rule.RulePriority,
			Action: LifecyclePolicyRuleAction{
				Type:               strings.ToUpper(rule.Action.Type),
				TargetStorageClass: strings.ToUpper(rule.Action.TargetStorageClass),
			},
		})
	}

	return previewed
}

// StartLifecyclePolicyPreview evaluates a policy, or the stored one without
// policyText, against the images of a repository.
func (s *MemoryStorage) StartLifecyclePolicyPreview(_ context.Context, repositoryName, policyText string) (*Repository, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rd, err := s.repositoryLocked(repositoryName)
	if err != nil {
		return nil, "", err
	}

	if policyText == "" {
		if rd, err = s.repositoryWithPolicyLocked(repositoryName); err != nil {
			return nil, "", err
		}

		policyText = rd.LifecyclePolicyText
	}

	rules, err := parseLifecyclePolicy(policyText)
	if err != nil {
		return nil, "", err
	}

	rd.preview = &LifecyclePreview{PolicyText: policyText, Images: rd.evaluateLifecycle(rules, time.Now())}

	return rd.Repository, policyText, nil
}

// LifecyclePolicyPreview returns the last preview of a repository.
func (s *MemoryStorage) LifecyclePolicyPreview(_ context.Context, repositoryName string) (*Repository, *LifecyclePreview, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rd, err := s.repositoryLocked(repositoryName)
	if err != nil {
		return nil, nil, err
	}

	if rd.preview == nil {
		return nil, nil, &ServiceError{
			Code:    "LifecyclePolicyPreviewNotFoundException",
			Message: "There is no dry run for this repository.",
		}
	}

	return rd.Repository, rd.preview, nil
}

// StartLifecyclePolicyPreview handles the StartLifecyclePolicyPreview API.
func (s *Service) StartLifecyclePolicyPreview(w http.ResponseWriter, r *http.Request) {
	var req StartLifecyclePolicyPreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	repo, text, err := s.storage.StartLifecyclePolicyPreview(r.Context(), req.RepositoryName, req.LifecyclePolicyText)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &StartLifecyclePolicyPreviewResponse{
		RegistryID:          repo.RegistryID,
		RepositoryName:      repo.RepositoryName,
		LifecyclePolicyText: text,
		Status:              previewInProgress,
	})
}

// check refuses the arguments that a page of a preview cannot take.
func (req *GetLifecyclePolicyPreviewRequest) check() error {
	if req.MaxResults != nil && (*req.MaxResults < 1 || *req.MaxResults > maxPreviewResults) {
		return invalidParameter("maxResults", fmt.Sprintf("must be between 1 and %d", maxPreviewResults))
	}

	if req.ImageIDs == nil {
		return nil
	}

	if len(req.ImageIDs) == 0 || len(req.ImageIDs) > maxImageIDs {
		return invalidParameter("imageIds", fmt.Sprintf("must hold between 1 and %d identifiers", maxImageIDs))
	}

	if req.MaxResults != nil || req.NextToken != "" {
		return invalidParameter("imageIds", "cannot be used with maxResults or nextToken")
	}

	return nil
}

// named reports whether one of the identifiers addresses the image, or whether
// there are none to choose by.
func named(ids []ImageIdentifier, img *Image) bool {
	return ids == nil || slices.ContainsFunc(ids, func(id ImageIdentifier) bool {
		return (id.ImageDigest != "" || id.ImageTag != "") &&
			(id.ImageDigest == "" || id.ImageDigest == img.ImageDigest) &&
			(id.ImageTag == "" || slices.Contains(img.Tags, id.ImageTag))
	})
}

// page returns the results that the request asks for, and the token of the
// next page.
func (p *LifecyclePreview) page(req *GetLifecyclePolicyPreviewRequest) ([]LifecyclePolicyPreviewResult, string, error) {
	var requested string
	if req.Filter != nil {
		requested = req.Filter.TagStatus
	}

	tagStatus, err := checkTagStatus(requested)
	if err != nil {
		return nil, "", err
	}

	listing := []string{previewListing, req.RepositoryName, tagStatus}
	entries := make([]imageEntry, len(p.Images))

	for i := range p.Images {
		entries[i] = imageEntry{image: p.Images[i].Image}
	}

	start := 0

	if req.NextToken != "" {
		after, err := decodeToken(req.NextToken, listing...)
		if err != nil {
			return nil, "", err
		}

		start = imagesStartIndex(entries, after)
	}

	limit := maxPreviewResults
	if req.MaxResults != nil {
		limit = int(*req.MaxResults)
	}

	results := []LifecyclePolicyPreviewResult{}

	for i := start; i < len(p.Images); i++ {
		img := p.Images[i].Image
		if !matchesTagStatus(tagStatus, len(img.Tags) > 0) || !named(req.ImageIDs, img) {
			continue
		}

		// Named images are all returned: they cannot be paged.
		if req.ImageIDs == nil && len(results) == limit {
			return results, encodeToken(imagesToken(entries[i-1]), listing...), nil
		}

		results = append(results, LifecyclePolicyPreviewResult{
			Action:              p.Images[i].Action,
			AppliedRulePriority: p.Images[i].RulePriority,
			ImageDigest:         img.ImageDigest,
			ImagePushedAt:       epochSeconds(img.PushedAt),
			ImageTags:           img.Tags,
			StorageClass:        strings.ToUpper(storageClassStandard),
		})
	}

	return results, "", nil
}

// summary counts the images of the preview by what is done with them.
func (p *LifecyclePreview) summary() LifecyclePolicyPreviewSummary {
	var summary LifecyclePolicyPreviewSummary

	archived := 0

	for i := range p.Images {
		if p.Images[i].Action.TargetStorageClass == "" {
			summary.ExpiringImageTotalCount++
		} else {
			archived++
		}
	}

	if archived > 0 {
		summary.TransitioningImageTotalCounts = []TransitioningImageTotalCount{
			{ImageTotalCount: archived, TargetStorageClass: strings.ToUpper(storageClassArchive)},
		}
	}

	return summary
}

// GetLifecyclePolicyPreview handles the GetLifecyclePolicyPreview API.
func (s *Service) GetLifecyclePolicyPreview(w http.ResponseWriter, r *http.Request) {
	var req GetLifecyclePolicyPreviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, "ValidationException", "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := req.check(); err != nil {
		handleError(w, err)

		return
	}

	repo, preview, err := s.storage.LifecyclePolicyPreview(r.Context(), req.RepositoryName)
	if err != nil {
		handleError(w, err)

		return
	}

	results, next, err := preview.page(&req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &GetLifecyclePolicyPreviewResponse{
		RegistryID:          repo.RegistryID,
		RepositoryName:      repo.RepositoryName,
		LifecyclePolicyText: preview.PolicyText,
		Status:              previewComplete,
		PreviewResults:      results,
		Summary:             preview.summary(),
		NextToken:           next,
	})
}
