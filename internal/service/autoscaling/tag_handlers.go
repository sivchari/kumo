package autoscaling

import (
	"context"
	"fmt"
)

const (
	defaultTagsPageSize = 50
	maxTagsPageSize     = 100
)

type describeTagsResult struct {
	Tags      []Tag  `xml:"Tags>member"`
	NextToken string `xml:"NextToken,omitempty"`
}

func (s *Service) tagOperations() map[string]operation {
	return map[string]operation{
		"CreateOrUpdateTags": handle(s.createOrUpdateTags),
		"DeleteTags":         handle(s.deleteTags),
		"DescribeTags":       handle(s.describeTags),
	}
}

func (s *Service) createOrUpdateTags(ctx context.Context, req *TagsRequest) (any, error) {
	if err := s.storage.CreateOrUpdateTags(ctx, req.Tags); err != nil {
		return nil, fmt.Errorf("failed to put tags: %w", err)
	}

	return noResult{}, nil
}

func (s *Service) deleteTags(ctx context.Context, req *TagsRequest) (any, error) {
	if err := s.storage.DeleteTags(ctx, req.Tags); err != nil {
		return nil, fmt.Errorf("failed to delete tags: %w", err)
	}

	return noResult{}, nil
}

func (s *Service) describeTags(ctx context.Context, req *DescribeTagsRequest) (any, error) {
	all, err := s.storage.DescribeTags(ctx, req.Filters)
	if err != nil {
		return nil, fmt.Errorf("failed to list tags: %w", err)
	}

	page, next, err := paginate(all, req.Page, defaultTagsPageSize, maxTagsPageSize)
	if err != nil {
		return nil, err
	}

	return &describeTagsResult{Tags: page, NextToken: next}, nil
}
