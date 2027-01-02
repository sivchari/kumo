//go:build integration

package integration

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/sivchari/golden"
)

// maxECRPages bounds a pagination loop, so that a token which never ends it
// fails the test instead of hanging it.
const maxECRPages = 200

// ecrListFunc reads one page of a list.
type ecrListFunc func(t *testing.T, maxResults *int32, token *string) ([]string, *string, error)

func TestECR_DescribeRepositoriesPaging(t *testing.T) {
	const prefix = "test-paging-repo-"

	client := newECRClient(t)

	for _, name := range []string{"c", "a", "d"} {
		createPagingRepository(t, client, prefix+name)
	}

	list := func(t *testing.T, maxResults *int32, token *string) ([]string, *string, error) {
		t.Helper()

		out, err := client.DescribeRepositories(t.Context(), &ecr.DescribeRepositoriesInput{
			MaxResults: maxResults, NextToken: token,
		})
		if err != nil {
			return nil, nil, err
		}

		page := make([]string, 0, len(out.Repositories))
		for _, repository := range out.Repositories {
			page = append(page, aws.ToString(repository.RepositoryName))
		}

		return page, out.NextToken, nil
	}

	own := func(pages []string) []string {
		names := strings.Split(strings.Join(pages, ","), ",")

		return slices.DeleteFunc(names, func(name string) bool { return !strings.HasPrefix(name, prefix) })
	}

	all := strings.Split(strings.Join(readECRPages(t, list, nil), ","), ",")
	total := int32(len(all))
	exact := readECRPages(t, list, aws.Int32(total))
	short := readECRPages(t, list, aws.Int32(total-1))

	_, token, err := list(t, aws.Int32(int32(slices.Index(all, prefix+"c")+1)), nil)
	if err != nil {
		t.Fatal(err)
	}

	createPagingRepository(t, client, prefix+"e")

	rest, _, err := list(t, nil, token)
	if err != nil {
		t.Fatal(err)
	}

	named, err := client.DescribeRepositories(t.Context(), &ecr.DescribeRepositoriesInput{
		RepositoryNames: []string{prefix + "d", prefix + "a"},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"pagesOfOne":        own(readECRPages(t, list, aws.Int32(1))),
		"exactPageCount":    len(exact),
		"oneShortPageCount": len(short),
		"addedBetweenPages": own([]string{strings.Join(rest, ",")}),
		"named":             len(named.Repositories),
	})

	assertECRListErrors(t, list)

	for name, input := range map[string]*ecr.DescribeRepositoriesInput{
		"names with maxResults": {RepositoryNames: []string{prefix + "a"}, MaxResults: aws.Int32(1)},
		"names with nextToken":  {RepositoryNames: []string{prefix + "a"}, NextToken: token},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := client.DescribeRepositories(t.Context(), input)
			assertAPIErrorCode(t, err, "InvalidParameterException")
		})
	}
}

func TestECR_ListImagesPaging(t *testing.T) {
	client := newECRClient(t)
	repository, other := "test-paging-list-images", "test-paging-list-images-other"
	createPagingRepository(t, client, repository)
	createPagingRepository(t, client, other)

	for i := range 3 {
		putPagingImage(t, client, repository, fmt.Sprintf("v%d", i+1))
	}

	list := func(name string) ecrListFunc {
		return func(t *testing.T, maxResults *int32, token *string) ([]string, *string, error) {
			t.Helper()

			out, err := client.ListImages(t.Context(), &ecr.ListImagesInput{
				RepositoryName: aws.String(name), MaxResults: maxResults, NextToken: token,
			})
			if err != nil {
				return nil, nil, err
			}

			page := make([]string, 0, len(out.ImageIds))
			for _, image := range out.ImageIds {
				page = append(page, aws.ToString(image.ImageTag))
			}

			return page, out.NextToken, nil
		}
	}

	readings := map[string][]string{}

	for name, maxResults := range map[string]int32{
		"pagesOfOne": 1, "oneMoreThanPage": 2, "exactPage": 3, "largestPage": 1000,
	} {
		readings[name] = readECRPages(t, list(repository), aws.Int32(maxResults))
	}

	first, token, err := list(repository)(t, aws.Int32(2), nil)
	if err != nil {
		t.Fatal(err)
	}

	// The newest image goes before the token, so no page repeats or gains it.
	putPagingImage(t, client, repository, "v4")

	rest, _, err := list(repository)(t, nil, token)
	if err != nil {
		t.Fatal(err)
	}

	readings["addedBetweenPages"] = []string{strings.Join(first, ","), strings.Join(rest, ",")}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), readings)

	assertECRListErrors(t, list(repository))

	_, _, err = list(other)(t, aws.Int32(1), token)
	assertAPIErrorCode(t, err, "InvalidParameterException")
}

// Without maxResults a list answers 100 items and the token of the rest.
func TestECR_DefaultPageSize(t *testing.T) {
	const count = 101

	client := newECRClient(t)
	prefix := uniqueName("test-default-page")

	for i := range count {
		createECRRepository(t, client, fmt.Sprintf("%s/%d", prefix, i))
	}

	repository := aws.String(prefix + "/0")
	for i := range count {
		putPagingImage(t, client, *repository, fmt.Sprintf("v%d", i))
	}

	repositories, err := client.DescribeRepositories(t.Context(), &ecr.DescribeRepositoriesInput{})
	if err != nil {
		t.Fatal(err)
	}

	listed, err := client.ListImages(t.Context(), &ecr.ListImagesInput{RepositoryName: repository})
	if err != nil {
		t.Fatal(err)
	}

	described, err := client.DescribeImages(t.Context(), &ecr.DescribeImagesInput{RepositoryName: repository})
	if err != nil {
		t.Fatal(err)
	}

	for operation, page := range map[string]struct {
		items int
		token *string
	}{
		"DescribeRepositories": {len(repositories.Repositories), repositories.NextToken},
		"ListImages":           {len(listed.ImageIds), listed.NextToken},
		"DescribeImages":       {len(described.ImageDetails), described.NextToken},
	} {
		if page.items != count-1 || page.token == nil {
			t.Errorf("%s = %d items, token %v, want %d and a token", operation, page.items, page.token != nil, count-1)
		}
	}
}

// assertECRListErrors checks what every list refuses.
func assertECRListErrors(t *testing.T, list ecrListFunc) {
	t.Helper()

	for _, maxResults := range []int32{0, 1001} {
		_, _, err := list(t, aws.Int32(maxResults), nil)
		assertAPIErrorCode(t, err, "InvalidParameterException")
	}

	_, _, err := list(t, nil, aws.String("not-a-token"))
	assertAPIErrorCode(t, err, "InvalidParameterException")
}

// readECRPages follows the tokens to the end and returns each page.
func readECRPages(t *testing.T, list ecrListFunc, maxResults *int32) []string {
	t.Helper()

	var (
		pages []string
		token *string
	)

	for len(pages) < maxECRPages {
		page, next, err := list(t, maxResults, token)
		if err != nil {
			t.Fatal(err)
		}

		pages = append(pages, strings.Join(page, ","))

		if next == nil {
			break
		}

		token = next
	}

	return pages
}

func createPagingRepository(t *testing.T, client *ecr.Client, name string) {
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
}

func putPagingImage(t *testing.T, client *ecr.Client, repository, tag string) {
	t.Helper()

	_, err := client.PutImage(t.Context(), &ecr.PutImageInput{
		RepositoryName: aws.String(repository),
		ImageTag:       aws.String(tag),
		ImageManifest:  aws.String(fmt.Sprintf(`{"schemaVersion":2,"tag":%q}`, tag)),
	})
	if err != nil {
		t.Fatal(err)
	}
}
