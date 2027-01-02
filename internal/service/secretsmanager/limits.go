package secretsmanager

import (
	"regexp"
	"unicode/utf8"
)

// Documented limits of what a request can set. Secrets Manager counts the
// length of a string in characters and of SecretBinary in bytes.
const (
	maxNameLength        = 512
	maxDescriptionLength = 2048
	maxKmsKeyIDLength    = 2048
	maxSecretValueLength = 65536
)

// namePattern holds the characters of a new secret's name. "!" is not one of
// them: it marks the names AWS services give the secrets they manage.
var namePattern = regexp.MustCompile(`^[a-zA-Z0-9/_+=.@-]+$`)

// longerThan reports whether s has more than limit characters.
func longerThan(s string, limit int) bool {
	return utf8.RuneCountInString(s) > limit
}

// validateName checks the name of a new secret.
func validateName(name string) error {
	switch {
	case name == "":
		return newError(errInvalidParameter, "You must provide a value for the Name parameter.")
	case longerThan(name, maxNameLength):
		return newError(errInvalidParameter, "Name must be between 1 and %d characters.", maxNameLength)
	case !namePattern.MatchString(name):
		return newError(errInvalidParameter, "You provided an invalid name for the secret.")
	default:
		return nil
	}
}

// validateSettings checks the members CreateSecret and UpdateSecret set besides
// the name.
func validateSettings(description, kmsKeyID, secretString string, secretBinary []byte) error {
	if longerThan(description, maxDescriptionLength) {
		return newError(errInvalidParameter, "Description must be at most %d characters.", maxDescriptionLength)
	}

	if err := validateKmsKeyID(kmsKeyID); err != nil {
		return err
	}

	return validateSecretValue(secretString, secretBinary)
}

// validateKmsKeyID checks the KMS key of a secret or of a replica.
func validateKmsKeyID(kmsKeyID string) error {
	if longerThan(kmsKeyID, maxKmsKeyIDLength) {
		return newError(errInvalidParameter, "KmsKeyId must be at most %d characters.", maxKmsKeyIDLength)
	}

	return nil
}

// validateSecretValue checks that a secret value is of one kind and within its
// size.
func validateSecretValue(secretString string, secretBinary []byte) error {
	if secretString != "" && len(secretBinary) > 0 {
		return newError(errInvalidParameter, "You can't specify both SecretString and SecretBinary.")
	}

	if longerThan(secretString, maxSecretValueLength) {
		return newError(errInvalidParameter, "SecretString must be at most %d characters.", maxSecretValueLength)
	}

	if len(secretBinary) > maxSecretValueLength {
		return newError(errInvalidParameter, "SecretBinary must be at most %d bytes.", maxSecretValueLength)
	}

	return nil
}
