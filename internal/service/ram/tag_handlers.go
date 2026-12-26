package ram

import (
	"context"
	"net/http"
)

// tagTarget returns the resource share that a tagging request names. The other
// taggable resource, a customer managed permission, does not exist in kumo;
// unknownCode is the error code for an ARN that names nothing.
func tagTarget(shareARN, resourceARN, unknownCode string) (string, *Error) {
	if (shareARN == "") == (resourceARN == "") {
		return "", newError(errInvalidParameter, "Specify either resourceShareArn or resourceArn.")
	}

	if shareARN != "" {
		return shareARN, checkShareARN(shareARN)
	}

	if err := checkARN("resourceArn", resourceARN); err != nil {
		return "", err
	}

	if _, ok := findPermission(resourceARN); ok {
		return "", newError(errInvalidParameter, "AWS managed permissions cannot be tagged.")
	}

	return "", newError(unknownCode, "Resource %s could not be found.", resourceARN)
}

// TagResource handles POST /tagresource.
func (s *Service) TagResource(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *TagResourceRequest) (any, *Error) {
		arn, err := tagTarget(req.ResourceShareARN, req.ResourceARN, errResourceArnNotFound)
		if err != nil {
			return nil, err
		}

		if len(req.Tags) == 0 {
			return nil, newError(errInvalidParameter, "tags is required.")
		}

		if err := validateTags(req.Tags); err != nil {
			return nil, err
		}

		if err := s.storage.TagResourceShare(ctx, arn, req.Tags); err != nil {
			return nil, err
		}

		return noContent{}, nil
	})
}

// UntagResource handles POST /untagresource.
func (s *Service) UntagResource(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *UntagResourceRequest) (any, *Error) {
		arn, err := tagTarget(req.ResourceShareARN, req.ResourceARN, errUnknownResource)
		if err != nil {
			return nil, err
		}

		if len(req.TagKeys) == 0 {
			return nil, newError(errInvalidParameter, "tagKeys is required.")
		}

		if err := s.storage.UntagResourceShare(ctx, arn, req.TagKeys); err != nil {
			return nil, err
		}

		return noContent{}, nil
	})
}
