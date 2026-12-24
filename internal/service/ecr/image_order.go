package ecr

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// compareImages orders ListImages: newest first, then by digest.
func compareImages(a, b *Image) int {
	return cmp.Or(b.PushedAt.Compare(a.PushedAt), strings.Compare(a.ImageDigest, b.ImageDigest))
}

// imagesToken returns the next token of the page after the one ending at last.
// It describes the place of last in the order, so it stays valid when that
// image is deleted.
func imagesToken(last *Image) string {
	return strconv.FormatInt(last.PushedAt.UnixNano(), 10) + ":" + last.ImageDigest
}

// imagesStartIndex returns where the page of nextToken starts in the sorted
// images. A token that cannot be read selects the first page.
func imagesStartIndex(images []*Image, nextToken string) int {
	pushedAt, digest, _ := strings.Cut(nextToken, ":")

	nanos, err := strconv.ParseInt(pushedAt, 10, 64)
	if err != nil {
		return 0
	}

	index, found := slices.BinarySearchFunc(images, &Image{PushedAt: time.Unix(0, nanos), ImageDigest: digest}, compareImages)
	if found {
		index++
	}

	return index
}
