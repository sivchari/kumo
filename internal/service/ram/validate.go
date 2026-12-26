package ram

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Association types.
const (
	associationPrincipal = "PRINCIPAL"
	associationResource  = "RESOURCE"
	associationSource    = "SOURCE"
)

// Tag limits of AWS RAM.
const (
	maxTags           = 50
	maxTagKeyLength   = 128
	maxTagValueLength = 256
	reservedTagPrefix = "aws:"
)

const (
	arnPrefix = "arn:"
	arnParts  = 6
)

var (
	accountIDPattern        = regexp.MustCompile(`^\d{12}$`)
	servicePrincipalPattern = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)*\.amazonaws\.com(\.cn)?$`)
)

// resourceKinds maps the ARN service and resource kind of a shareable resource
// to its resource type.
var resourceKinds = map[string]string{
	"codebuild/project":                     typeCodeBuildProject,
	"codebuild/report-group":                typeCodeBuildReportGroup,
	"ec2/prefix-list":                       typeEC2PrefixList,
	"ec2/subnet":                            typeEC2Subnet,
	"ec2/transit-gateway":                   typeEC2TransitGateway,
	"ec2/transit-gateway-multicast-domain":  typeEC2MulticastDomain,
	"glue/catalog":                          typeGlueCatalog,
	"glue/database":                         typeGlueDatabase,
	"glue/table":                            typeGlueTable,
	"license-manager/license-configuration": typeLicenseConfiguration,
	"rds/cluster":                           typeRDSCluster,
	"route53resolver/resolver-rule":         typeRoute53ResolverRule,
	"ssm/parameter":                         typeSSMParameter,
}

// entity is a principal, resource or source to associate with a share.
type entity struct {
	Type string
	ID   string
	// External says that a principal is outside the organization.
	External bool
}

type parsedARN struct {
	service  string
	account  string
	resource string
}

func parseARN(value string) (parsedARN, bool) {
	parts := strings.SplitN(value, ":", arnParts)
	if len(parts) != arnParts || parts[0] != "arn" || parts[1] == "" || parts[2] == "" || parts[5] == "" {
		return parsedARN{}, false
	}

	return parsedARN{service: parts[2], account: parts[4], resource: parts[5]}, true
}

// resourceTypeOf returns the resource type of a shareable resource ARN.
func resourceTypeOf(arn string) (string, bool) {
	parsed, ok := parseARN(arn)
	if !ok {
		return "", false
	}

	kind := parsed.resource
	if i := strings.IndexAny(kind, "/:"); i >= 0 {
		kind = kind[:i]
	}

	resourceType, ok := resourceKinds[parsed.service+"/"+kind]

	return resourceType, ok
}

// resourceEntity checks that accountID may share the resource.
func resourceEntity(arn, accountID string) (entity, *Error) {
	parsed, ok := parseARN(arn)
	if !ok {
		return entity{}, newError(errMalformedArn, "The specified resource ARN is not valid: %s", arn)
	}

	if _, ok := resourceTypeOf(arn); !ok {
		return entity{}, newError(errInvalidParameter, "Resources of this type cannot be shared: %s", arn)
	}

	if parsed.account != accountID {
		return entity{}, newError(errOperationNotPermitted, "You can share only resources that you own: %s", arn)
	}

	return entity{Type: associationResource, ID: arn}, nil
}

// principalEntity parses a principal. internal reports whether an account is
// inside the organization of the calling account.
func principalEntity(id string, internal func(accountID string) bool) (entity, *Error) {
	principal := entity{Type: associationPrincipal, ID: id}

	switch {
	case accountIDPattern.MatchString(id):
		principal.External = !internal(id)
	case servicePrincipalPattern.MatchString(id):
	case strings.HasPrefix(id, arnPrefix):
		parsed, ok := parseARN(id)
		if !ok {
			return entity{}, newError(errMalformedArn, "The specified principal ARN is not valid: %s", id)
		}

		kind, _, _ := strings.Cut(parsed.resource, "/")

		switch {
		case parsed.service == "organizations" && (kind == "organization" || kind == "ou"):
		case parsed.service == "iam" && (kind == "role" || kind == "user"):
			principal.External = !internal(parsed.account)
		default:
			return entity{}, newError(errInvalidParameter, "The principal is not valid: %s", id)
		}
	default:
		return entity{}, newError(errInvalidParameter, "The principal is not valid: %s", id)
	}

	return principal, nil
}

// sourceEntity parses a source constraint: an account ID, ARN, organization ID
// or organization path.
func sourceEntity(id string) (entity, *Error) {
	if strings.HasPrefix(id, arnPrefix) {
		if _, ok := parseARN(id); !ok {
			return entity{}, newError(errMalformedArn, "The specified source ARN is not valid: %s", id)
		}
	} else if !accountIDPattern.MatchString(id) && !strings.HasPrefix(id, "o-") {
		return entity{}, newError(errInvalidParameter, "The source is not valid: %s", id)
	}

	return entity{Type: associationSource, ID: id}, nil
}

// entitiesOf parses everything a request names, each entity once. accountID
// owns what is shared, and internal is as in principalEntity.
func entitiesOf(
	principals, resources, sources []string, accountID string, internal func(string) bool,
) ([]entity, *Error) {
	parsers := []struct {
		ids   []string
		parse func(string) (entity, *Error)
	}{
		{principals, func(id string) (entity, *Error) { return principalEntity(id, internal) }},
		{resources, func(id string) (entity, *Error) { return resourceEntity(id, accountID) }},
		{sources, sourceEntity},
	}

	var entities []entity

	for _, p := range parsers {
		for _, id := range p.ids {
			e, err := p.parse(id)
			if err != nil {
				return nil, err
			}

			if !slices.Contains(entities, e) {
				entities = append(entities, e)
			}
		}
	}

	return entities, nil
}

// validateTags checks the tags of one request.
func validateTags(tags []Tag) *Error {
	seen := make(map[string]bool, len(tags))

	for _, tag := range tags {
		switch {
		case tag.Key == "" || utf8.RuneCountInString(tag.Key) > maxTagKeyLength:
			return newError(errInvalidParameter, "A tag key must have 1 to %d characters", maxTagKeyLength)
		case utf8.RuneCountInString(tag.Value) > maxTagValueLength:
			return newError(errInvalidParameter, "A tag value must have at most %d characters", maxTagValueLength)
		case strings.HasPrefix(strings.ToLower(tag.Key), reservedTagPrefix):
			return newError(errTagPolicyViolation, "Tag keys that start with %q are reserved", reservedTagPrefix)
		case seen[tag.Key]:
			return newError(errInvalidParameter, "Duplicate tag key: %s", tag.Key)
		}

		seen[tag.Key] = true
	}

	if len(tags) > maxTags {
		return newError(errTagLimitExceeded, "A resource share can have at most %d tags", maxTags)
	}

	return nil
}

// mergeTags returns current with the tags of added, which replace those with
// the same key.
func mergeTags(current, added []Tag) []Tag {
	merged := slices.Clone(current)

	for _, tag := range added {
		if i := slices.IndexFunc(merged, func(t Tag) bool { return t.Key == tag.Key }); i >= 0 {
			merged[i] = tag
		} else {
			merged = append(merged, tag)
		}
	}

	return merged
}
