package ecr

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// compareImages orders ListImages and DescribeImages: newest first, then by
// digest.
func compareImages(a, b *Image) int {
	return cmp.Or(b.PushedAt.Compare(a.PushedAt), strings.Compare(a.ImageDigest, b.ImageDigest))
}

// imageEntry is one entry of ListImages: an image under one of its tags. An
// entry of DescribeImages is an image alone, with a zero id.
type imageEntry struct {
	image *Image
	id    ImageIdentifier
}

// compareEntries orders the entries of ListImages by image, then by tag.
func compareEntries(a, b imageEntry) int {
	return cmp.Or(compareImages(a.image, b.image), strings.Compare(a.id.ImageTag, b.id.ImageTag))
}

// imagesToken returns the next token of the page after the one ending at last.
// It describes the place of last in the order, so it stays valid when that
// image or tag is deleted.
func imagesToken(last imageEntry) string {
	return strconv.FormatInt(last.image.PushedAt.UnixNano(), 10) + ":" + last.image.ImageDigest + "@" + last.id.ImageTag
}

// imagesStartIndex returns where the page of nextToken starts in the sorted
// entries. A token that cannot be read selects the first page.
func imagesStartIndex(entries []imageEntry, nextToken string) int {
	pushedAt, rest, _ := strings.Cut(nextToken, ":")
	digest, tag, _ := strings.Cut(rest, "@")

	nanos, err := strconv.ParseInt(pushedAt, 10, 64)
	if err != nil {
		return 0
	}

	last := imageEntry{image: &Image{PushedAt: time.Unix(0, nanos), ImageDigest: digest}, id: ImageIdentifier{ImageTag: tag}}

	index, found := slices.BinarySearchFunc(entries, last, compareEntries)
	if found {
		index++
	}

	return index
}
