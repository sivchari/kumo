//go:build integration

package integration

import (
	"context"
	"fmt"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/sivchari/golden"
)

func TestECR_RepushKeepsImagePosition(t *testing.T) {
	client := newECRClient(t)
	repository := createECRRepository(t, client, uniqueName("test-repush"))

	put := func(manifest, tag string) {
		t.Helper()

		_, err := client.PutImage(t.Context(), &ecr.PutImageInput{
			RepositoryName: aws.String(repository),
			ImageManifest:  aws.String(fmt.Sprintf(`{"schemaVersion":2,"name":%q}`, manifest)),
			ImageTag:       aws.String(tag),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	list := func(maxResults *int32, token *string) ([]string, *string) {
		t.Helper()

		out, err := client.ListImages(t.Context(), &ecr.ListImagesInput{
			RepositoryName: aws.String(repository), MaxResults: maxResults, NextToken: token,
		})
		if err != nil {
			t.Fatal(err)
		}

		tags := make([]string, 0, len(out.ImageIds))
		for _, image := range out.ImageIds {
			tags = append(tags, aws.ToString(image.ImageTag))
		}

		return tags, out.NextToken
	}

	put("older", "v1")
	put("newer", "v2")

	first, token := list(aws.Int32(1), nil)

	// The same manifest, so the same digest, under another tag.
	put("older", "stable")

	rest, _ := list(nil, token)
	all, _ := list(nil, nil)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string][]string{
		"firstPage": first,
		"restPage":  rest,
		"all":       all,
	})
}

func TestECR_DescribeUnknownRepository(t *testing.T) {
	client := newECRClient(t)
	repository := createECRRepository(t, client, uniqueName("test-known-repo"))

	for name, repositories := range map[string][]string{
		"unknown":              {uniqueName("test-unknown-repo")},
		"known and an unknown": {repository, uniqueName("test-unknown-repo")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := client.DescribeRepositories(t.Context(), &ecr.DescribeRepositoriesInput{
				RepositoryNames: repositories,
			})
			assertAPIErrorCode(t, err, "RepositoryNotFoundException")
		})
	}
}

func createECRRepository(t *testing.T, client *ecr.Client, name string) string {
	t.Helper()

	_, err := client.CreateRepository(t.Context(), &ecr.CreateRepositoryInput{RepositoryName: aws.String(name)})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DeleteRepository(context.Background(), &ecr.DeleteRepositoryInput{
			RepositoryName: aws.String(name), Force: true,
		})
	})

	return name
}
