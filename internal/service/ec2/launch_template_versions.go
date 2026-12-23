package ec2

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// launchTemplateVersionDataFilters are the DescribeLaunchTemplateVersions
// filters that compare one parameter of the version's data.
var launchTemplateVersionDataFilters = map[string]string{
	"ebs-optimized":           "EbsOptimized",
	"host-resource-group-arn": "Placement.HostResourceGroupArn",
	"http-endpoint":           "MetadataOptions.HttpEndpoint",
	"http-tokens":             "MetadataOptions.HttpTokens",
	"iam-instance-profile":    "IamInstanceProfile.Arn",
	launchFilterImageID:       "ImageId",
	launchFilterInstanceType:  "InstanceType",
	launchFilterKernelID:      "KernelId",
	"ram-disk-id":             "RamDiskId",
}

// launchTemplateVersionFilters are the other documented filters. The request
// data has no member for the IPv4 metadata endpoint, so "http-protocol-ipv4"
// matches nothing.
var launchTemplateVersionFilters = map[string]func(*LaunchTemplate, *LaunchTemplateVersion) []string{
	launchFilterCreateTime: func(_ *LaunchTemplate, v *LaunchTemplateVersion) []string {
		return []string{formatEC2Time(v.CreateTime)}
	},
	"is-default-version": func(t *LaunchTemplate, v *LaunchTemplateVersion) []string {
		return []string{strconv.FormatBool(v.Number == t.DefaultVersion)}
	},
	"http-protocol-ipv4": func(*LaunchTemplate, *LaunchTemplateVersion) []string { return nil },
	"license-configuration-arn": func(_ *LaunchTemplate, v *LaunchTemplateVersion) []string {
		return groupFieldValues(v.Data, "LicenseSpecification", "LicenseConfigurationArn")
	},
	"network-card-index": func(_ *LaunchTemplate, v *LaunchTemplateVersion) []string {
		return append(groupFieldValues(v.Data, "NetworkInterface", "NetworkCardIndex"),
			groupFieldValues(v.Data, "SecondaryInterface", "NetworkCardIndex")...)
	},
}

// groupFieldValues returns the field of every "<prefix>.N" entry that sets it.
func groupFieldValues(data url.Values, prefix, field string) []string {
	var out []string

	for _, g := range indexedGroups(data, prefix) {
		if v, ok := g[field]; ok {
			out = append(out, v)
		}
	}

	return out
}

// templateVersion is a version together with the template it belongs to.
type templateVersion struct {
	template *LaunchTemplate
	version  *LaunchTemplateVersion
}

// key orders versions by template and then by number, and names a page start.
func (tv templateVersion) key() string {
	return fmt.Sprintf("%s/%020d", tv.template.ID, tv.version.Number)
}

// versionQuery is what a DescribeLaunchTemplateVersions request selects.
type versionQuery struct {
	ref LaunchTemplateRef
	// versions are numbers, $Latest or $Default; none selects every version.
	versions []string
	// minVersion and maxVersion bound the numbers, both inclusive; zero is no
	// bound.
	minVersion int64
	maxVersion int64
	filters    map[string][]string
	page       pageRequest
}

func versionBound(form url.Values, name string) (int64, error) {
	raw := form.Get(name)
	if raw == "" {
		return 0, nil
	}

	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, invalidValue(name, raw)
	}

	return n, nil
}

func parseVersionQuery(form url.Values) (*versionQuery, error) {
	q := &versionQuery{
		ref:      launchTemplateRefFromForm(form, ""),
		versions: parseIndexedListFromForm(form, paramLaunchTemplateVersion),
		filters:  parseFiltersFromForm(form),
	}

	valid := slices.Collect(maps.Keys(launchTemplateVersionFilters))
	valid = slices.AppendSeq(valid, maps.Keys(launchTemplateVersionDataFilters))

	if err := validateFilterNames(q.filters, valid...); err != nil {
		return nil, err
	}

	var err error

	if q.page, err = parsePageRequest(form, minLaunchTemplateResults, maxLaunchTemplateResults); err != nil {
		return nil, err
	}

	if q.minVersion, err = versionBound(form, "MinVersion"); err != nil {
		return nil, err
	}

	if q.maxVersion, err = versionBound(form, "MaxVersion"); err != nil {
		return nil, err
	}

	if err := q.checkTarget(); err != nil {
		return nil, err
	}

	return q, nil
}

// checkTarget checks that the request names one template, or asks for the
// latest or default versions of all of them.
func (q *versionQuery) checkTarget() error {
	named := q.ref.ID != "" || q.ref.Name != ""

	if q.ref.ID != "" && q.ref.Name != "" {
		return &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: "Specify either the launch template ID or the launch template name, but not both.",
		}
	}

	if named {
		return nil
	}

	if len(q.versions) == 0 {
		return &Error{
			Code:    errCodeMissingParameter,
			Message: "The request must contain the parameter LaunchTemplateId or LaunchTemplateName",
		}
	}

	for _, v := range q.versions {
		if v != launchTemplateVersionLatest && v != launchTemplateVersionDefault {
			return invalidValue(paramLaunchTemplateVersion, v)
		}
	}

	return nil
}

// match returns the versions of the template that the request selects.
func (q *versionQuery) match(t *LaunchTemplate) ([]templateVersion, error) {
	var numbers []int64

	for _, spec := range q.versions {
		n, err := t.versionNumber(spec)
		if err != nil {
			return nil, err
		}

		numbers = append(numbers, n)
	}

	if len(q.versions) == 0 {
		for n := range t.Versions {
			numbers = append(numbers, n)
		}
	}

	slices.Sort(numbers)

	var out []templateVersion

	for _, n := range slices.Compact(numbers) {
		v := t.Versions[n]
		if n < q.minVersion || (q.maxVersion != 0 && n > q.maxVersion) || !q.matchesFilters(t, v) {
			continue
		}

		out = append(out, templateVersion{template: t, version: v})
	}

	return out, nil
}

func (q *versionQuery) matchesFilters(t *LaunchTemplate, v *LaunchTemplateVersion) bool {
	return matchFilterValues(q.filters, func(name string) []string {
		if key, ok := launchTemplateVersionDataFilters[name]; ok {
			return nonEmpty(v.Data.Get(key))
		}

		return launchTemplateVersionFilters[name](t, v)
	})
}

func (s *Service) describeLaunchTemplateVersions(r *http.Request) ([]templateVersion, string, error) {
	q, err := parseVersionQuery(r.Form)
	if err != nil {
		return nil, "", err
	}

	var ids, names []string

	if q.ref.ID != "" {
		ids = []string{q.ref.ID}
	}

	if q.ref.Name != "" {
		names = []string{q.ref.Name}
	}

	templates, err := s.storage.DescribeLaunchTemplates(r.Context(), ids, names)
	if err != nil {
		return nil, "", fmt.Errorf("describe launch template versions failed: %w", err)
	}

	var selected []templateVersion

	for _, t := range templates {
		versions, err := q.match(t)
		if err != nil {
			return nil, "", err
		}

		selected = append(selected, versions...)
	}

	for _, tv := range selected {
		if err := checkResolveAlias(r.Form.Get(paramResolveAlias) == valueTrue, tv.version.Data); err != nil {
			return nil, "", err
		}
	}

	slices.SortFunc(selected, func(a, b templateVersion) int { return strings.Compare(a.key(), b.key()) })

	return paginate(selected, templateVersion.key, q.page)
}

// DescribeLaunchTemplateVersions handles the DescribeLaunchTemplateVersions
// action.
func (s *Service) DescribeLaunchTemplateVersions(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	versions, next, err := s.describeLaunchTemplateVersions(r)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLLaunchTemplateVersion, 0, len(versions))
	for _, tv := range versions {
		items = append(items, convertToXMLLaunchTemplateVersion(tv.template, tv.version))
	}

	writeEC2XMLResponse(w, XMLDescribeLaunchTemplateVersionsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Versions:  items,
		NextToken: next,
	})
}
