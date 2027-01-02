package ecr

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// aged is an image pushed age ago, named by its digest.
type aged struct {
	digest string
	age    time.Duration
	tags   []string
	names  []string // the images that an index names
}

// evaluation is a policy of rules applied to images.
type evaluation struct {
	images []aged
	rules  []string
	// want holds "digest:priority" of each image acted on, newest first.
	want string
}

const day = 24 * time.Hour

// Tags and outcomes that several cases share.
const (
	alpha1 = "alpha-1"
	alpha2 = "alpha-2"
	beta1  = "beta-1"
	beta2  = "beta-2"
	beta3  = "beta-3"
	onlyA  = "A:1"
)

// repositoryOf returns a repository holding the images.
func repositoryOf(now time.Time, images ...aged) *repositoryData {
	rd := &repositoryData{Images: map[string]*Image{}}

	for _, img := range images {
		manifest := `{"schemaVersion":2}`

		if len(img.names) > 0 {
			children := make([]string, len(img.names))
			for i, name := range img.names {
				children[i] = `{"digest":"` + name + `"}`
			}

			manifest = `{"schemaVersion":2,"manifests":[` + strings.Join(children, ",") + `]}`
		}

		rd.Images[img.digest] = &Image{
			ImageDigest:   img.digest,
			Tags:          img.tags,
			ImageManifest: manifest,
			PushedAt:      now.Add(-img.age),
		}
	}

	return rd
}

// newestTagged returns a rule that keeps the newest image with tags of the
// patterns.
func newestTagged(priority int, patterns ...string) string {
	return ruleOf(priority, `"tagStatus":"tagged","tagPatternList":["`+strings.Join(patterns, `","`)+
		`"],"countType":"imageCountMoreThan","countNumber":1`)
}

// pushedBefore returns a rule for the images of the tag status that are older
// than days.
func pushedBefore(priority int, tagStatus string, days int) string {
	return ruleOf(priority, fmt.Sprintf(`"tagStatus":%q,"countType":"sinceImagePushed","countUnit":"days",`+
		`"countNumber":%d`, tagStatus, days))
}

// checkEvaluations evaluates each case and compares what is acted on.
func checkEvaluations(t *testing.T, tests map[string]evaluation) {
	t.Helper()

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			rules, err := parseLifecyclePolicy(policyOf(tt.rules...))
			if err != nil {
				t.Fatalf("parseLifecyclePolicy: %v", err)
			}

			now := time.Now()

			previewed := repositoryOf(now, tt.images...).evaluateLifecycle(rules, now)

			got := make([]string, len(previewed))
			for i, p := range previewed {
				got[i] = fmt.Sprintf("%s:%d", p.Image.ImageDigest, p.RulePriority)
			}

			if joined := strings.Join(got, " "); joined != tt.want {
				t.Errorf("acted on %q, want %q", joined, tt.want)
			}
		})
	}
}

// documentedEvaluations returns the examples of
// https://docs.aws.amazon.com/AmazonECR/latest/userguide/lifecycle_policy_examples.html.
func documentedEvaluations() map[string]evaluation {
	prodAndBeta := []aged{
		{digest: "A", age: 10 * day, tags: []string{beta1, "prod-1"}},
		{digest: "B", age: 9 * day, tags: []string{beta2, "prod-2"}},
		{digest: "C", age: 8 * day, tags: []string{beta3}},
	}

	return map[string]evaluation{
		"higher rule shields prod": {prodAndBeta, []string{newestTagged(1, "prod*"), newestTagged(2, "beta*")}, onlyA},
		"higher rule takes beta":   {prodAndBeta, []string{newestTagged(1, "beta*"), newestTagged(2, "prod*")}, "B:1 A:1"},
		"every pattern has to match": {
			images: []aged{
				{digest: "A", age: 12 * day, tags: []string{alpha1}},
				{digest: "B", age: 11 * day, tags: []string{beta1}},
				{digest: "C", age: 10 * day, tags: []string{alpha2, beta2}},
				{digest: "D", age: 4 * day, tags: []string{"alpha-3"}},
				{digest: "E", age: 3 * day, tags: []string{beta3}},
				{digest: "F", age: 2 * day, tags: []string{"alpha-4", "beta-4"}},
			},
			rules: []string{ruleOf(1, `"tagStatus":"tagged","tagPatternList":["alpha*","beta*"],`+
				`"countType":"sinceImagePushed","countUnit":"days","countNumber":5`)},
			want: "C:1",
		},
		"further tags do not matter": {
			images: []aged{
				{digest: "A", age: 10 * day, tags: []string{alpha1, beta1, "gamma-1"}},
				{digest: "B", age: 9 * day, tags: []string{alpha2, beta2}},
				{digest: "C", age: 8 * day, tags: []string{"alpha-3", beta3, "gamma-2"}},
			},
			rules: []string{newestTagged(1, "alpha*", "beta*")},
			want:  "B:1 A:1",
		},
		"any takes untagged too": {
			images: []aged{
				{digest: "A", age: 4 * day, tags: []string{alpha1}},
				{digest: "B", age: 3 * day, tags: []string{beta1}},
				{digest: "C", age: 2 * day},
				{digest: "D", age: day, tags: []string{alpha2}},
			},
			rules: []string{ruleOf(1, anyImages)},
			want:  "C:1 B:1 A:1",
		},
		"an image is taken by one rule": {
			images: []aged{
				{digest: "A", age: 4 * day, tags: []string{alpha1, beta1}},
				{digest: "B", age: 3 * day},
				{digest: "C", age: 2 * day, tags: []string{alpha2}},
				{digest: "D", age: day, tags: []string{"0a1b2c"}},
				{digest: "E", age: day / 2},
			},
			rules: []string{newestTagged(1, "alpha*"), pushedBefore(2, "untagged", 1), ruleOf(3, anyImages)},
			want:  "D:3 B:2 A:1",
		},
	}
}

// selectionEvaluations returns cases for what a selection takes.
func selectionEvaluations() map[string]evaluation {
	return map[string]evaluation{
		"every prefix has to match": {
			images: []aged{
				{digest: "A", age: 2 * day, tags: []string{"dev-1", "qa-1"}},
				{digest: "B", age: day, tags: []string{"dev-2"}},
				{digest: "C", age: day / 2, tags: []string{"dev-3", "qa-2"}},
			},
			rules: []string{ruleOf(1, `"tagStatus":"tagged","tagPrefixList":["dev","qa"],`+
				`"countType":"imageCountMoreThan","countNumber":1`)},
			want: onlyA,
		},
		"only * is a wildcard": {
			images: []aged{
				{digest: "A", age: 3 * day, tags: []string{"v1x2"}},
				{digest: "B", age: 2 * day, tags: []string{"v1.2"}},
				{digest: "C", age: day, tags: []string{"rv1.3"}},
				{digest: "D", age: day / 2, tags: []string{"v1.4"}},
			},
			rules: []string{newestTagged(1, "v1.*")},
			want:  "B:1",
		},
		"age counts whole days": {
			images: []aged{
				{digest: "A", age: 2*day + time.Second, tags: []string{"old"}},
				{digest: "B", age: 2 * day, tags: []string{"new"}},
			},
			rules: []string{pushedBefore(1, "any", 2)},
			want:  onlyA,
		},
		"never pulled counts from the push": {
			images: []aged{{digest: "A", age: 40 * day, tags: []string{"dev-1"}}},
			rules:  []string{ruleOf(1, devImages)},
			want:   onlyA,
		},
		"nothing is archived yet": {
			images: []aged{{digest: "A", age: 400 * day}},
			rules: []string{ruleOf(1, `"tagStatus":"any","storageClass":"archive",`+
				`"countType":"sinceImageTransitioned","countUnit":"days","countNumber":90`)},
		},
		"an index keeps what it names": {
			images: []aged{
				{digest: "I", age: day, tags: []string{"multi"}, names: []string{"A"}},
				{digest: "A", age: 30 * day},
				{digest: "B", age: 31 * day},
			},
			rules: []string{pushedBefore(1, "untagged", 14)},
			want:  "B:1",
		},
		"an index goes with what it names": {
			images: []aged{
				{digest: "I", age: 20 * day, tags: []string{"multi"}, names: []string{"A"}},
				{digest: "A", age: 30 * day},
			},
			rules: []string{pushedBefore(1, "any", 14)},
			want:  "I:1 A:1",
		},
	}
}

func TestEvaluateLifecycle_DocumentedExamples(t *testing.T) {
	t.Parallel()
	checkEvaluations(t, documentedEvaluations())
}

func TestEvaluateLifecycle_Selections(t *testing.T) {
	t.Parallel()
	checkEvaluations(t, selectionEvaluations())
}

func TestCheckPolicyText_Documents(t *testing.T) {
	t.Parallel()

	const statement = `{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam::111122223333:root"},"Action":["ecr:BatchGetImage"]}`

	of := func(statements string) string { return `{"Version":"2012-10-17","Statement":` + statements + `}` }

	tests := map[string]struct {
		text  string
		valid bool
	}{
		"a list of statements": {text: of("[" + statement + "]"), valid: true},
		"one statement":        {text: of(statement), valid: true},
		"negated members": {
			text:  of(`[{"Effect":"Deny","NotPrincipal":"*","NotAction":"ecr:*"}]`),
			valid: true,
		},
		"empty":                 {text: ""},
		"not JSON":              {text: "allow everything"},
		"no statement":          {text: `{"Version":"2012-10-17"}`},
		"empty statements":      {text: of("[]")},
		"statement of text":     {text: of(`"Allow"`)},
		"unknown effect":        {text: of(strings.Replace(statement, "Allow", "Permit", 1))},
		"members in lower case": {text: of(`{"effect":"Allow","principal":"*","action":"ecr:*"}`)},
		"no action":             {text: of(`{"Effect":"Allow","Principal":"*"}`)},
		"no principal":          {text: of(`{"Effect":"Allow","Action":"ecr:*"}`)},
		"longer than 10 KiB":    {text: of(statement) + strings.Repeat(" ", maxPolicyLength)},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if err := checkPolicyText("repository", tt.text); (err == nil) != tt.valid {
				t.Errorf("checkPolicyText() = %v, want valid %v", err, tt.valid)
			}
		})
	}
}
