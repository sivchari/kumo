//go:build integration

package integration

import (
	"errors"
	"slices"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsmiddleware "github.com/aws/aws-sdk-go-v2/aws/middleware"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

// newTwoVersions returns a versioned bucket whose "key" holds "v1" and then
// "v2", and the version ID of "v1".
func newTwoVersions(t *testing.T, bucket string) (o nullVersionObject, first *string) {
	t.Helper()

	o = newNullVersionObject(t, bucket)
	setVersioning(t, o.client, bucket, types.BucketVersioningStatusEnabled)
	o.put(t, "v1")

	head, err := o.client.HeadObject(t.Context(), &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String("key")})
	if err != nil {
		t.Fatal(err)
	}

	o.put(t, "v2")

	return o, head.VersionId
}

// allUsersCanRead reports whether the ACL of the version grants READ to
// everyone.
func (o nullVersionObject) allUsersCanRead(t *testing.T, versionID *string) bool {
	t.Helper()

	out, err := o.client.GetObjectAcl(t.Context(), &s3.GetObjectAclInput{
		Bucket: aws.String(o.bucket), Key: aws.String("key"), VersionId: versionID,
	})
	if err != nil {
		t.Fatal(err)
	}

	return slices.ContainsFunc(out.Grants, func(g types.Grant) bool {
		return g.Permission == types.PermissionRead && g.Grantee != nil && g.Grantee.URI != nil
	})
}

// An ACL belongs to the version it was put on, and a new version starts with the
// default one.
func TestS3_Versioning_ACLBelongsToTheVersion(t *testing.T) {
	o, first := newTwoVersions(t, "test-version-acl")

	everyone := &types.AccessControlPolicy{
		Owner: &types.Owner{ID: aws.String("owner")},
		Grants: []types.Grant{{
			Permission: types.PermissionRead,
			Grantee:    &types.Grantee{Type: types.TypeGroup, URI: aws.String("http://acs.amazonaws.com/groups/global/AllUsers")},
		}},
	}
	putACL := func(versionID *string) {
		if _, err := o.client.PutObjectAcl(t.Context(), &s3.PutObjectAclInput{
			Bucket: aws.String(o.bucket), Key: aws.String("key"), VersionId: versionID, AccessControlPolicy: everyone,
		}); err != nil {
			t.Fatal(err)
		}
	}

	putACL(first)

	if !o.allUsersCanRead(t, first) || o.allUsersCanRead(t, nil) {
		t.Errorf("after an ACL on v1: v1 public = %v, current public = %v", o.allUsersCanRead(t, first), o.allUsersCanRead(t, nil))
	}

	putACL(nil)
	o.put(t, "v3")

	if o.allUsersCanRead(t, nil) {
		t.Error("the new version took over the ACL of the one before")
	}
}

// tags returns the tag set of the version of key.
func (o nullVersionObject) tags(t *testing.T, key string, versionID *string) map[string]string {
	t.Helper()

	out, err := o.client.GetObjectTagging(t.Context(), &s3.GetObjectTaggingInput{
		Bucket: aws.String(o.bucket), Key: aws.String(key), VersionId: versionID,
	})
	if err != nil {
		t.Fatal(err)
	}

	tags := make(map[string]string, len(out.TagSet))
	for _, tag := range out.TagSet {
		tags[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
	}

	return tags
}

// Tags are put on, copied from and removed from the version a request names.
func TestS3_Versioning_TagsBelongToTheVersion(t *testing.T) {
	o, first := newTwoVersions(t, "test-version-tags")

	if _, err := o.client.PutObjectTagging(t.Context(), &s3.PutObjectTaggingInput{
		Bucket: aws.String(o.bucket), Key: aws.String("key"), VersionId: first,
		Tagging: &types.Tagging{TagSet: []types.Tag{{Key: aws.String("team"), Value: aws.String("platform")}}},
	}); err != nil {
		t.Fatal(err)
	}

	if v1, current := o.tags(t, "key", first), o.tags(t, "key", nil); v1["team"] != "platform" || len(current) != 0 {
		t.Errorf("after tagging v1: v1 = %v, current = %v", v1, current)
	}

	if _, err := o.client.CopyObject(t.Context(), &s3.CopyObjectInput{
		Bucket: aws.String(o.bucket), Key: aws.String("copy"),
		CopySource: aws.String(o.bucket + "/key?versionId=" + aws.ToString(first)),
	}); err != nil {
		t.Fatal(err)
	}

	if got := o.tags(t, "copy", nil); got["team"] != "platform" {
		t.Errorf("tags of the copy of v1 = %v", got)
	}

	if _, err := o.client.DeleteObjectTagging(t.Context(), &s3.DeleteObjectTaggingInput{
		Bucket: aws.String(o.bucket), Key: aws.String("key"), VersionId: first,
	}); err != nil {
		t.Fatal(err)
	}

	if got := o.tags(t, "key", first); len(got) != 0 {
		t.Errorf("tags of v1 after deleting them = %v", got)
	}
}

// restore asks to restore the current object and returns the HTTP status.
func (o nullVersionObject) restore(t *testing.T) int {
	t.Helper()

	out, err := o.client.RestoreObject(t.Context(), &s3.RestoreObjectInput{
		Bucket: aws.String(o.bucket), Key: aws.String("key"),
		RestoreRequest: &types.RestoreRequest{Days: aws.Int32(1)},
	})
	if err != nil {
		t.Fatal(err)
	}

	raw, ok := awsmiddleware.GetRawResponse(out.ResultMetadata).(*smithyhttp.Response)
	if !ok {
		t.Fatal("no raw response")
	}

	return raw.StatusCode
}

// A new version has not been restored, whatever the one before was.
func TestS3_Versioning_RestoreBelongsToTheVersion(t *testing.T) {
	o, _ := newTwoVersions(t, "test-version-restore")
	o.restore(t)
	o.put(t, "v3")

	if got := o.restore(t); got != 202 {
		t.Errorf("first restore of the new version = %d, want 202", got)
	}
}

// A versioning configuration without a Status leaves the bucket's state.
func TestS3_Versioning_ConfigurationWithoutStatusKeepsTheState(t *testing.T) {
	o := newNullVersionObject(t, "test-versioning-without-status")
	setVersioning(t, o.client, o.bucket, types.BucketVersioningStatusEnabled)
	setVersioning(t, o.client, o.bucket, "")

	out, err := o.client.GetBucketVersioning(t.Context(), &s3.GetBucketVersioningInput{Bucket: aws.String(o.bucket)})
	if err != nil {
		t.Fatal(err)
	}

	if out.Status != types.BucketVersioningStatusEnabled {
		t.Errorf("status = %q, want Enabled", out.Status)
	}
}

// An empty version ID names no version: the request is refused, and nothing is
// deleted.
func TestS3_Versioning_RefusesAnEmptyVersionID(t *testing.T) {
	o := newNullVersionObject(t, "test-empty-version-id")
	o.put(t, "kept")

	_, err := o.client.DeleteObject(t.Context(), &s3.DeleteObjectInput{
		Bucket: aws.String(o.bucket), Key: aws.String("key"), VersionId: aws.String(""),
	})

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "InvalidArgument" {
		t.Errorf("DeleteObject with an empty version ID = %v, want InvalidArgument", err)
	}

	if got := o.read(t, nil); got != "kept" {
		t.Errorf("object = %q, want %q", got, "kept")
	}
}

// The objects of a bucket that never had versioning are listed as the null
// version, which deletes them.
func TestS3_ListObjectVersions_UnversionedObjectIsTheNullVersion(t *testing.T) {
	o := newNullVersionObject(t, "test-list-null-version")
	o.put(t, "body")

	out, err := o.client.ListObjectVersions(t.Context(), &s3.ListObjectVersionsInput{Bucket: aws.String(o.bucket)})
	if err != nil {
		t.Fatal(err)
	}

	if len(out.Versions) != 1 || aws.ToString(out.Versions[0].VersionId) != "null" {
		t.Fatalf("versions = %+v, want one with ID null", out.Versions)
	}

	o.delete(t, out.Versions[0].VersionId)

	objects, err := o.client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{Bucket: aws.String(o.bucket)})
	if err != nil {
		t.Fatal(err)
	}

	if len(objects.Contents) != 0 {
		t.Errorf("%d objects left", len(objects.Contents))
	}
}
