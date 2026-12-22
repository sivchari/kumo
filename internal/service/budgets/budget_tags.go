package budgets

import (
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// arnPartition is the partition of the budget and action ARNs kumo emits.
const arnPartition = "aws"

// budgetARNPrefix returns the ARN prefix shared by every budget of the account.
func budgetARNPrefix() string {
	return "arn:" + arnPartition + ":budgets::" + service.AccountID() + ":budget/"
}

// maxResourceARNLength is the documented length limit of ResourceARN.
const maxResourceARNLength = 1011

// parseResourceARN splits a budget or budget action ARN into the budget name
// and, for an action ARN, the action ID.
func parseResourceARN(arn string) (budgetName, actionID string, err *Error) {
	rest, ok := strings.CutPrefix(arn, budgetARNPrefix())
	if !ok || len(arn) > maxResourceARNLength {
		return "", "", invalidParameter("ResourceARN %q is not a valid budget or budget action ARN", arn)
	}

	budgetName, actionID, isAction := strings.Cut(rest, actionPathSegment)

	if verr := validateBudgetName(budgetName); verr != nil {
		return "", "", verr
	}

	if isAction {
		if verr := validateActionID(actionID); verr != nil {
			return "", "", verr
		}
	}

	return budgetName, actionID, nil
}

// tagResource implements the TagResource API.
func (s *Service) tagResource(req *TagResourceRequest) (*EmptyResponse, error) {
	budgetName, actionID, err := parseResourceARN(req.ResourceARN)
	if err != nil {
		return nil, err
	}

	if req.ResourceTags == nil {
		return nil, invalidParameter("ResourceTags is required")
	}

	if err := validateTags(req.ResourceTags); err != nil {
		return nil, err
	}

	if err := s.storage.TagResource(budgetName, actionID, req.ResourceTags); err != nil {
		return nil, err
	}

	return &EmptyResponse{}, nil
}

// untagResource implements the UntagResource API.
func (s *Service) untagResource(req *UntagResourceRequest) (*EmptyResponse, error) {
	budgetName, actionID, err := parseResourceARN(req.ResourceARN)
	if err != nil {
		return nil, err
	}

	if req.ResourceTagKeys == nil || len(req.ResourceTagKeys) > maxTags {
		return nil, invalidParameter("ResourceTagKeys must contain at most %d keys", maxTags)
	}

	for _, key := range req.ResourceTagKeys {
		if err := validateTagKey(key); err != nil {
			return nil, err
		}
	}

	if err := s.storage.UntagResource(budgetName, actionID, req.ResourceTagKeys); err != nil {
		return nil, err
	}

	return &EmptyResponse{}, nil
}

// listTagsForResource implements the ListTagsForResource API.
func (s *Service) listTagsForResource(req *ListTagsForResourceRequest) (*ListTagsForResourceResponse, error) {
	budgetName, actionID, err := parseResourceARN(req.ResourceARN)
	if err != nil {
		return nil, err
	}

	tags, lerr := s.storage.ListTags(budgetName, actionID)
	if lerr != nil {
		return nil, lerr
	}

	return &ListTagsForResourceResponse{ResourceTags: tags}, nil
}
