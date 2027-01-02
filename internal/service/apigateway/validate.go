package apigateway

import (
	"maps"
	"regexp"
	"slices"
	"strings"
)

const integrationTypeMock = "MOCK"

var (
	stageNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	// A path part is literal text, or one variable, greedy when it ends in "+".
	pathPartPattern = regexp.MustCompile(`^([a-zA-Z0-9._:-]+|\{[a-zA-Z0-9._:-]+\+?\})$`)
)

// checkStageName refuses a name no stage can have.
func checkStageName(name string) error {
	switch {
	case name == "":
		return badRequest("Stage name must be non-empty")
	case !stageNamePattern.MatchString(name):
		return badRequest("Stage name only allows a-zA-Z0-9_")
	default:
		return nil
	}
}

// checkPathPart refuses a resource called part under parentID: a part that is
// not a path part, that a sibling has, or that would be a second variable there.
func (d *RestAPIData) checkPathPart(parentID, part string) error {
	if !pathPartPattern.MatchString(part) {
		return badRequest("Resource's path part only allow a-zA-Z0-9._-: or a valid greedy path variable " +
			"and curly braces at the beginning and the end.")
	}

	for _, sibling := range d.Resources {
		if sibling.ParentID != parentID {
			continue
		}

		if sibling.PathPart == part {
			return &ServiceError{
				Code:    errConflict,
				Message: "Another resource with the same parent already has this name: " + part,
			}
		}

		if strings.HasPrefix(part, "{") && strings.HasPrefix(sibling.PathPart, "{") {
			return badRequest("A sibling (" + sibling.PathPart + ") of this resource already has a variable path part " +
				"-- only one is allowed")
		}
	}

	return nil
}

// checkMethod refuses a method that cannot be added to resource.
func (d *RestAPIData) checkMethod(resource *Resource, httpMethod string, req *PutMethodRequest) error {
	verbs := []string{"ANY", "DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT"}
	if !slices.Contains(verbs, httpMethod) {
		return badRequest("Invalid HttpMethod specified. Valid options are GET,PUT,POST,DELETE,PATCH,OPTIONS,HEAD,ANY")
	}

	if _, exists := resource.ResourceMethods[httpMethod]; exists {
		return &ServiceError{Code: errConflict, Message: "Method already exists for this resource"}
	}

	return d.checkMethodAuthorizer(req.AuthorizationType, req.AuthorizerID)
}

// checkMethodAuthorizer refuses an authorization type that needs an authorizer
// the API does not have.
func (d *RestAPIData) checkMethodAuthorizer(authorizationType, authorizerID string) error {
	if authorizationType != authTypeCustom && authorizationType != authorizerTypeCognito {
		return nil
	}

	if _, exists := d.Authorizers[authorizerID]; !exists {
		return badRequest("Invalid authorizer ID specified. Setting the authorization type to CUSTOM or " +
			"COGNITO_USER_POOLS requires a valid authorizer.")
	}

	return nil
}

// checkIntegration refuses an integration without what its type needs.
func checkIntegration(req *PutIntegrationRequest) error {
	switch {
	case req.Type == integrationTypeMock:
		return nil
	case req.HTTPMethod == "":
		return badRequest("Enumeration value for HttpMethod must be non-empty")
	case req.URI == "":
		return badRequest("Invalid integration URI: an integration of type " + req.Type + " needs one")
	default:
		return nil
	}
}

// checkDeployable refuses to deploy an API without methods, or with a method
// that has no integration.
func (d *RestAPIData) checkDeployable() error {
	methods := 0

	for _, resource := range d.Resources {
		for _, name := range slices.Sorted(maps.Keys(resource.ResourceMethods)) {
			if resource.ResourceMethods[name].MethodIntegration == nil {
				return badRequest("No integration defined for method")
			}

			methods++
		}
	}

	if methods == 0 {
		return badRequest("The REST API doesn't contain any methods")
	}

	return nil
}

// moveResource puts resource, called part, under parentID.
func (d *RestAPIData) moveResource(resource *Resource, parentID, part string) error {
	if resource.ParentID == "" {
		return badRequest("Cannot update the root resource")
	}

	parent, exists := d.Resources[parentID]
	if !exists {
		return &ServiceError{Code: errResourceNotFound, Message: msgInvalidResourceID}
	}

	if d.isWithin(parentID, resource.ID) {
		return badRequest("A resource cannot be moved under itself")
	}

	// The resource is not its own sibling.
	delete(d.Resources, resource.ID)
	err := d.checkPathPart(parentID, part)
	d.Resources[resource.ID] = resource

	if err != nil {
		return err
	}

	resource.ParentID, resource.PathPart = parentID, part
	d.rebuildPath(resource, parent.Path)

	return nil
}

// isWithin reports whether the resource id is ancestorID or below it.
func (d *RestAPIData) isWithin(id, ancestorID string) bool {
	seen := map[string]bool{}

	for resource := d.Resources[id]; resource != nil && !seen[resource.ID]; resource = d.Resources[resource.ParentID] {
		if resource.ID == ancestorID {
			return true
		}

		seen[resource.ID] = true
	}

	return false
}

// rebuildPath sets the path of resource and of everything below it, the parent
// of resource being at parentPath.
func (d *RestAPIData) rebuildPath(resource *Resource, parentPath string) {
	resource.Path = buildPath(parentPath, resource.PathPart)

	for _, child := range d.Resources {
		if child.ParentID == resource.ID {
			d.rebuildPath(child, resource.Path)
		}
	}
}

// removeResource removes the resource id and everything below it.
func (d *RestAPIData) removeResource(id string) {
	delete(d.Resources, id)

	for childID, child := range d.Resources {
		if child.ParentID == id {
			d.removeResource(childID)
		}
	}
}

func badRequest(message string) error {
	return &ServiceError{Code: errBadRequest, Message: message}
}
