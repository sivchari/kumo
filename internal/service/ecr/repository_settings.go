package ecr

import (
	"fmt"
	"slices"
)

// The encryption types of a repository, of which AES256 is the default.
const (
	encryptionAES256  = "AES256"
	encryptionKMS     = "KMS"
	encryptionKMSDSSE = "KMS_DSSE"
)

// checkEncryption refuses an encryption type that ECR does not have.
func checkEncryption(config *EncryptionConfiguration) error {
	types := []string{encryptionAES256, encryptionKMS, encryptionKMSDSSE}
	if config != nil && config.EncryptionType != "" && !slices.Contains(types, config.EncryptionType) {
		return invalidParameter("encryptionConfiguration.encryptionType", fmt.Sprintf("must be one of %v", types))
	}

	return nil
}

// fillDefaults sets the settings that ECR reports of every repository and the
// request, or an earlier version of kumo, left out.
func (r *Repository) fillDefaults() {
	if r.ImageTagMutability == "" {
		r.ImageTagMutability = mutabilityMutable
	}

	if r.ImageScanningConfiguration == nil {
		r.ImageScanningConfiguration = &ImageScanningConfiguration{}
	}

	switch {
	case r.EncryptionConfiguration == nil:
		r.EncryptionConfiguration = &EncryptionConfiguration{EncryptionType: encryptionAES256}
	case r.EncryptionConfiguration.EncryptionType == "":
		config := *r.EncryptionConfiguration
		config.EncryptionType = encryptionAES256
		r.EncryptionConfiguration = &config
	}
}
