package ecr

import (
	"encoding/json"
	"fmt"
	"regexp"
	"unicode/utf8"
)

// The limits that the API model sets on what is stored.
const (
	minRepositoryNameLength = 2
	maxRepositoryNameLength = 256
	maxManifestLength       = 4 << 20
)

// repositoryNamePattern is the form of a repository name in the API model.
var repositoryNamePattern = regexp.MustCompile(
	`^[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*(/[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*)*$`)

// imageTagPattern is the form of an image tag.
var imageTagPattern = regexp.MustCompile(`^[a-zA-Z0-9\-_.]{1,300}$`)

// checkRepositoryName refuses a name that a new repository cannot have. A
// repository stored under such a name by an earlier version stays usable.
func checkRepositoryName(name string) error {
	if len(name) < minRepositoryNameLength || len(name) > maxRepositoryNameLength ||
		!repositoryNamePattern.MatchString(name) {
		return invalidParameter("repositoryName", fmt.Sprintf("must be %d to %d characters and satisfy "+
			"regular expression '%s'", minRepositoryNameLength, maxRepositoryNameLength, repositoryNamePattern))
	}

	return nil
}

// checkImageTag refuses a tag that a push cannot set. An empty one pushes
// without a tag.
func checkImageTag(tag string) error {
	if tag != "" && !imageTagPattern.MatchString(tag) {
		return invalidParameter("imageTag", fmt.Sprintf("must satisfy regular expression '%s'", imageTagPattern))
	}

	return nil
}

// checkManifest refuses a manifest that is no JSON object of a manifest's
// members. It asks for no layers, as there is no API to upload them.
func checkManifest(manifest string) error {
	const parameter = "imageManifest"

	if manifest == "" || utf8.RuneCountInString(manifest) > maxManifestLength {
		return invalidParameter(parameter, fmt.Sprintf("must have 1 to %d characters", maxManifestLength))
	}

	var (
		object map[string]json.RawMessage
		typed  imageManifest
	)

	if json.Unmarshal([]byte(manifest), &object) != nil || object == nil ||
		json.Unmarshal([]byte(manifest), &typed) != nil {
		return invalidParameter(parameter, "Invalid JSON syntax")
	}

	return nil
}
