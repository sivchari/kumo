package ecr

import (
	"net/http"
	"strings"
	"sync"
	"testing"
)

// Overlapping requests share the settings, tags and policy of a repository,
// which only -race shows going wrong.
func TestMemoryStorage_ConcurrentRequests(t *testing.T) {
	t.Parallel()

	svc := newServiceWithImage(t, `{"repositoryName":"repo","imageManifest":"{\"n\":0}","imageTag":"v0"}`)

	var wg sync.WaitGroup

	const resource = `"resourceArn":"arn:aws:ecr:us-east-1:000000000000:repository/repo"`

	for _, request := range []struct {
		handler http.HandlerFunc
		body    string
	}{
		// The first and third keep adding a tag to an image and taking it away.
		{svc.PutImage, `{"repositoryName":"repo","imageManifest":"{\"n\":0}","imageTag":"v1"}`},
		{svc.PutImage, `{"repositoryName":"repo","imageManifest":"{\"n\":1}","imageTag":"v2"}`},
		{svc.BatchDeleteImage, `{"repositoryName":"repo","imageIds":[{"imageTag":"v1"}]}`},
		{svc.PutImageTagMutability, `{"repositoryName":"repo","imageTagMutability":"MUTABLE"}`},
		{svc.TagResource, `{` + resource + `,"tags":[{"Key":"env","Value":"dev"}]}`},
		{svc.UntagResource, `{` + resource + `,"tagKeys":["env"]}`},
		{svc.ListTagsForResource, `{` + resource + `}`},
		{svc.PutLifecyclePolicy, policyRequest},
		{svc.DeleteLifecyclePolicy, repoRequest},
		{svc.GetLifecyclePolicy, repoRequest},
		{svc.DescribeRepositories, `{}`},
		{svc.DescribeImages, repoRequest},
		{svc.ListImages, repoRequest},
		{svc.BatchGetImage, `{"repositoryName":"repo","imageIds":[{"imageTag":"v0"}]}`},
	} {
		wg.Go(func() {
			for range 300 {
				call(t, request.handler, request.body)
			}
		})
	}

	wg.Wait()
}

func TestNewMemoryStorage_Region(t *testing.T) {
	t.Setenv("AWS_DEFAULT_REGION", "eu-west-1")

	got := call(t, New(NewMemoryStorage()).CreateRepository, repoRequest)

	for _, want := range []string{"arn:aws:ecr:eu-west-1:", ".dkr.ecr.eu-west-1.amazonaws.com/repo"} {
		if !strings.Contains(got, want) {
			t.Errorf("repository = %s, want %s", got, want)
		}
	}
}
