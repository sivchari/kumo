package ecr

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// policyOf returns the lifecycle policy of the rules.
func policyOf(rules ...string) string {
	return `{"rules":[` + strings.Join(rules, ",") + `]}`
}

// ruleOf returns a rule of the priority with the members of its selection, and
// expires what it selects.
func ruleOf(priority int, selection string) string {
	return `{"rulePriority":` + strconv.Itoa(priority) + `,"description":"images that the rule selects",` +
		`"selection":{` + selection + `},"action":{"type":"expire"}}`
}

// Selections that are valid on their own.
const (
	anyImages      = `"tagStatus":"any","countType":"imageCountMoreThan","countNumber":1`
	untaggedImages = `"tagStatus":"untagged","countType":"sinceImagePushed","countUnit":"days","countNumber":14`
	prodImages     = `"tagStatus":"tagged","tagPrefixList":["prod"],"countType":"imageCountMoreThan","countNumber":5`
	devImages      = `"tagStatus":"tagged","tagPatternList":["dev-*"],"countType":"sinceImagePulled",` +
		`"countUnit":"days","countNumber":30`
)

// validPolicies returns policies that ECR takes, by what is in them.
func validPolicies() map[string]string {
	archive := `{"rulePriority":1,"selection":{` + anyImages + `},` +
		`"action":{"type":"transition","targetStorageClass":"archive"}}`
	archived := ruleOf(2, `"tagStatus":"any","storageClass":"archive","countType":"sinceImageTransitioned",`+
		`"countUnit":"days","countNumber":90`)

	return map[string]string{
		"one rule": policyOf(ruleOf(1, anyImages)),
		"every tag status": policyOf(ruleOf(1, prodImages), ruleOf(2, devImages), ruleOf(3, untaggedImages),
			ruleOf(9, anyImages)),
		"rules in any order":      policyOf(ruleOf(2, anyImages), ruleOf(1, untaggedImages)),
		"archive and then expire": policyOf(archive, archived),
		"four wildcards":          policyOf(ruleOf(1, strings.Replace(devImages, "dev-*", "a*b*c*d*e", 1))),
	}
}

// invalidRules returns policies that ECR refuses for the members of a rule.
func invalidRules() map[string]string {
	of := func(selection, old, replacement string) string {
		return policyOf(ruleOf(1, strings.Replace(selection, old, replacement, 1)))
	}
	acting := func(old, replacement string) string {
		return strings.Replace(policyOf(ruleOf(1, anyImages)), old, replacement, 1)
	}

	return map[string]string{
		"priority 0":                   policyOf(ruleOf(0, anyImages)),
		"priority of text":             acting(`"rulePriority":1`, `"rulePriority":"1"`),
		"unknown tag status":           of(anyImages, "any", "some"),
		"tagged without tags":          of(anyImages, "any", "tagged"),
		"untagged with prefixes":       of(prodImages, "tagged", "untagged"),
		"prefixes and patterns":        policyOf(ruleOf(1, prodImages+`,"tagPatternList":["a"]`)),
		"five wildcards":               of(devImages, "dev-*", "a*b*c*d*e*"),
		"unknown count type":           of(anyImages, "MoreThan", "LessThan"),
		"count of 0":                   of(anyImages, `"countNumber":1`, `"countNumber":0`),
		"unit with a count":            policyOf(ruleOf(1, anyImages+`,"countUnit":"days"`)),
		"age without a unit":           of(untaggedImages, `"countUnit":"days",`, ""),
		"age in hours":                 of(untaggedImages, "days", "hours"),
		"transitioned without archive": of(untaggedImages, "sinceImagePushed", "sinceImageTransitioned"),
		"archive without transitioned": policyOf(ruleOf(1, anyImages+`,"storageClass":"archive"`)),
		"archiving an archived image": strings.Replace(policyOf(ruleOf(1, `"tagStatus":"any","storageClass":"archive",`+
			`"countType":"sinceImageTransitioned","countUnit":"days","countNumber":90`)),
			`"type":"expire"`, `"type":"transition","targetStorageClass":"archive"`, 1),
		"unknown action":              acting("expire", "delete"),
		"expire with a target":        acting(`"expire"`, `"expire","targetStorageClass":"archive"`),
		"transition without a target": acting("expire", "transition"),
	}
}

// invalidDocuments returns policies that ECR refuses as a whole.
func invalidDocuments() map[string]string {
	any1 := ruleOf(1, anyImages)

	return map[string]string{
		"not JSON":                strings.Repeat("policy ", 20),
		"an array":                `[` + any1 + `]`,
		"no rules":                `{"rules":[],"pad":"` + strings.Repeat("p", 100) + `"}`,
		"shorter than 100":        `{"rules":[{"rulePriority":1,"selection":{}}]}`,
		"longer than 30720":       policyOf(strings.Replace(any1, "selects", strings.Repeat("d", 30720), 1)),
		"priority twice":          policyOf(ruleOf(1, untaggedImages), any1),
		"any before another":      policyOf(any1, ruleOf(2, untaggedImages)),
		"two untagged rules":      policyOf(ruleOf(1, untaggedImages), ruleOf(2, untaggedImages)),
		"the same prefixes twice": policyOf(ruleOf(1, prodImages), ruleOf(2, prodImages)),
	}
}

// A policy is refused when it is put, as Terraform would otherwise report a
// successful apply of one that ECR turns down.
func TestPutLifecyclePolicy_Format(t *testing.T) {
	t.Parallel()

	for valid, policies := range map[bool][]map[string]string{
		true:  {validPolicies()},
		false: {invalidRules(), invalidDocuments()},
	} {
		for _, group := range policies {
			for name, policy := range group {
				t.Run(name, func(t *testing.T) {
					t.Parallel()

					checkPolicy(t, policy, valid)
				})
			}
		}
	}
}

// checkPolicy puts the policy and checks whether it is taken.
func checkPolicy(t *testing.T, policy string, valid bool) {
	t.Helper()

	svc := New(NewMemoryStorage())
	call(t, svc.CreateRepository, repoRequest)

	body, err := json.Marshal(map[string]string{"repositoryName": "repo", "lifecyclePolicyText": policy})
	if err != nil {
		t.Fatal(err)
	}

	got := call(t, svc.PutLifecyclePolicy, string(body))
	if refused := strings.Contains(got, errInvalidParameter); refused == valid {
		t.Errorf("response = %.300s, want valid %v", got, valid)
	}
}
