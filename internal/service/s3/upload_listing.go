package s3

import "cmp"

// uploadQuery is what ListMultipartUploads was asked to list.
type uploadQuery struct {
	prefix         string
	delimiter      string
	keyMarker      string
	uploadIDMarker string
	size           int
}

// groupUploads splits the uploads into those listed by key and the common
// prefixes that stand for the keys holding the delimiter after the prefix.
func groupUploads(all []*MultipartUpload, query uploadQuery) (uploads []*MultipartUpload, prefixes []string) {
	for _, upload := range all {
		common := ""
		if query.delimiter != "" {
			common = extractCommonPrefix(upload.Key, query.prefix, query.delimiter)
		}

		switch {
		case common == "":
			uploads = append(uploads, upload)
		// A prefix that does not follow the key marker was listed before it.
		case common > query.keyMarker && (len(prefixes) == 0 || prefixes[len(prefixes)-1] != common):
			prefixes = append(prefixes, common)
		}
	}

	return uploads, prefixes
}

// uploadPage returns the page that the query selects of the uploads with its
// prefix, sorted by key and then upload id.
//
// A common prefix counts as one entry of the page.
func uploadPage(all []*MultipartUpload, query uploadQuery) ListMultipartUploadsResult {
	uploads, prefixes := groupUploads(all, query)
	uploads = uploadsAfter(uploads, query.keyMarker, query.uploadIDMarker)

	var (
		listed, grouped int
		endsWithPrefix  bool
	)

	for listed+grouped < query.size && (listed < len(uploads) || grouped < len(prefixes)) {
		endsWithPrefix = grouped < len(prefixes) && (listed == len(uploads) || prefixes[grouped] < uploads[listed].Key)
		if endsWithPrefix {
			grouped++
		} else {
			listed++
		}
	}

	result := ListMultipartUploadsResult{
		Xmlns:          s3Namespace,
		Prefix:         query.prefix,
		Delimiter:      query.delimiter,
		KeyMarker:      query.keyMarker,
		UploadIDMarker: query.uploadIDMarker,
		MaxUploads:     query.size,
		IsTruncated:    query.size > 0 && (listed < len(uploads) || grouped < len(prefixes)),
		CommonPrefixes: toCommonPrefixes(prefixes[:grouped]),
	}

	for _, upload := range uploads[:listed] {
		result.Uploads = append(result.Uploads, UploadInfo{
			Key:          upload.Key,
			UploadID:     upload.UploadID,
			Initiated:    upload.Initiated.UTC().Format(timeFormatISO),
			StorageClass: cmp.Or(upload.Metadata[storageClassHeader], storageClassStandard),
		})
	}

	// S3 names the last upload of every page, not only of a truncated one, and
	// a common prefix only when the next page starts after it.
	if listed > 0 {
		result.NextKeyMarker, result.NextUploadIDMarker = uploads[listed-1].Key, uploads[listed-1].UploadID
	}

	if result.IsTruncated && endsWithPrefix {
		result.NextKeyMarker, result.NextUploadIDMarker = prefixes[grouped-1], ""
	}

	return result
}
