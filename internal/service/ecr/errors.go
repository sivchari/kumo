package ecr

import "fmt"

// Error codes.
const (
	errRepositoryNotFound      = "RepositoryNotFoundException"
	errRepositoryAlreadyExists = "RepositoryAlreadyExistsException"
	errRepositoryNotEmpty      = "RepositoryNotEmptyException"
	errImageAlreadyExists      = "ImageAlreadyExistsException"
	errImageTagAlreadyExists   = "ImageTagAlreadyExistsException"
	errImageDigestDoesNotMatch = "ImageDigestDoesNotMatchException"
	errImageNotFound           = "ImageNotFoundException"
	errImagesNotReferenced     = "ReferencedImagesNotFoundException"
	errInvalidParameter        = "InvalidParameterException"
	errInvalidTagParameter     = "InvalidTagParameterException"
	errTooManyTags             = "TooManyTagsException"
	errLifecyclePolicyNotFound = "LifecyclePolicyNotFoundException"
)

// repositoryNotFound is the error for a repository that the registry lacks.
func repositoryNotFound(name, registryID string) error {
	return &ServiceError{
		Code:    errRepositoryNotFound,
		Message: fmt.Sprintf("The repository with name '%s' does not exist in the registry with id '%s'", name, registryID),
	}
}

// invalidParameter is the error for a parameter that breaks a constraint.
func invalidParameter(parameter, constraint string) error {
	return &ServiceError{
		Code:    errInvalidParameter,
		Message: fmt.Sprintf("Invalid parameter at '%s' failed to satisfy constraint: '%s'", parameter, constraint),
	}
}
