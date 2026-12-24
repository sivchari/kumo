package ec2

import (
	"slices"
	"time"
)

// PublicImageParameter returns the ID of the catalog image a public Systems
// Manager parameter holds, and when that image was created.
//
// It is the one source of these parameters: Systems Manager answers them from
// it, and RunInstances reads them from Systems Manager.
func PublicImageParameter(name string) (amiID string, created time.Time, ok bool) {
	for i := range imageCatalog {
		img := &imageCatalog[i]
		if !slices.Contains(img.PublicParameters, name) {
			continue
		}

		// The catalog's dates are constants in this format.
		created, _ = time.Parse(time.RFC3339, img.CreationDate)

		return img.ID, created, true
	}

	return "", time.Time{}, false
}
