package ram

import (
	"net/http"
	"slices"
	"strings"
)

// Values of permissionType.
const (
	permissionTypeAll             = "ALL"
	permissionTypeCustomerManaged = "CUSTOMER_MANAGED"
)

const permissionAttachable = "ATTACHABLE"

// lookupPermission returns the permission that a request names.
func lookupPermission(arn string) (*managedPermission, *Error) {
	if err := checkARN("permissionArn", arn); err != nil {
		return nil, err
	}

	permission, ok := findPermission(arn)
	if !ok {
		return nil, newError(errUnknownResource, "Permission %s could not be found.", arn)
	}

	return permission, nil
}

// checkPermissionVersion rejects versions other than the only one there is.
func checkPermissionVersion(version *int) *Error {
	if version != nil && *version != 1 {
		return newError(errInvalidParameter, "The permission has no version %d.", *version)
	}

	return nil
}

func toPermissionSummary(p *managedPermission) PermissionSummary {
	return PermissionSummary{
		ARN:                   p.arn(),
		CreationTime:          epoch(p.created),
		DefaultVersion:        true,
		FeatureSet:            featureSetStandard,
		IsResourceTypeDefault: p.isDefault,
		LastUpdatedTime:       epoch(p.created),
		Name:                  p.name,
		PermissionType:        permissionTypeAWSManaged,
		ResourceType:          p.resourceType,
		Status:                permissionAttachable,
		Version:               managedPermissionsVersion,
	}
}

// catalog returns the permissions that pass the filters of the request. There
// are no customer managed ones.
func catalog(req *ListPermissionsRequest) []PermissionSummary {
	if req.PermissionType == permissionTypeCustomerManaged {
		return nil
	}

	var found []PermissionSummary

	for i := range managedPermissions {
		p := &managedPermissions[i]
		if req.ResourceType == "" || strings.EqualFold(p.resourceType, req.ResourceType) {
			found = append(found, toPermissionSummary(p))
		}
	}

	return found
}

// ListPermissions handles POST /listpermissions.
func (s *Service) ListPermissions(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(req *ListPermissionsRequest) (any, *Error) {
		types := []string{"", permissionTypeAll, permissionTypeAWSManaged, permissionTypeCustomerManaged}
		if !slices.Contains(types, req.PermissionType) {
			return nil, newError(errInvalidParameter, "permissionType is not valid: %s", req.PermissionType)
		}

		selected, next, err := paginate(catalog(req), page{req.MaxResults, req.NextToken})
		if err != nil {
			return nil, err
		}

		return ListPermissionsResponse{NextToken: next, Permissions: selected}, nil
	})
}

// GetPermission handles POST /getpermission.
func (s *Service) GetPermission(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(req *GetPermissionRequest) (any, *Error) {
		permission, err := lookupPermission(req.PermissionARN)
		if err != nil {
			return nil, err
		}

		if err := checkPermissionVersion(req.PermissionVersion); err != nil {
			return nil, err
		}

		out := toPermissionSummary(permission)
		out.Permission = permission.policy

		return GetPermissionResponse{Permission: out}, nil
	})
}

// changePermission handles AssociateResourceSharePermission and
// DisassociateResourceSharePermission.
func (s *Service) changePermission(
	w http.ResponseWriter, r *http.Request, operation string,
	change func(req *SharePermissionRequest, permission *managedPermission) *Error,
) {
	serve(w, r, func(req *SharePermissionRequest) (any, *Error) {
		return s.once(operation, req.ClientToken, req, func(token string) (any, *Error) {
			if err := checkShareARN(req.ResourceShareARN); err != nil {
				return nil, err
			}

			permission, err := lookupPermission(req.PermissionARN)
			if err != nil {
				return nil, err
			}

			if err := change(req, permission); err != nil {
				return nil, err
			}

			return ReturnValueResponse{ClientToken: token, ReturnValue: true}, nil
		})
	})
}

// AssociateResourceSharePermission handles POST
// /associateresourcesharepermission.
func (s *Service) AssociateResourceSharePermission(w http.ResponseWriter, r *http.Request) {
	s.changePermission(w, r, "AssociateResourceSharePermission",
		func(req *SharePermissionRequest, permission *managedPermission) *Error {
			if err := checkPermissionVersion(req.PermissionVersion); err != nil {
				return err
			}

			return s.storage.AssociateResourceSharePermission(req.ResourceShareARN, permission, req.Replace)
		})
}

// DisassociateResourceSharePermission handles POST
// /disassociateresourcesharepermission.
func (s *Service) DisassociateResourceSharePermission(w http.ResponseWriter, r *http.Request) {
	s.changePermission(w, r, "DisassociateResourceSharePermission",
		func(req *SharePermissionRequest, permission *managedPermission) *Error {
			return s.storage.DisassociateResourceSharePermission(req.ResourceShareARN, permission)
		})
}

// ListResourceSharePermissions handles POST /listresourcesharepermissions.
func (s *Service) ListResourceSharePermissions(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(req *ListResourceSharePermissionsRequest) (any, *Error) {
		if err := checkShareARN(req.ResourceShareARN); err != nil {
			return nil, err
		}

		share, err := s.storage.Share(req.ResourceShareARN)
		if err != nil {
			return nil, err
		}

		var found []PermissionSummary

		for _, attached := range share.Permissions {
			permission, ok := findPermission(attached.ARN)
			if !ok {
				continue
			}

			summary := toPermissionSummary(permission)
			summary.Status, summary.LastUpdatedTime = statusAssociated, epoch(attached.UpdatedAt)
			found = append(found, summary)
		}

		selected, next, err := paginate(found, page{req.MaxResults, req.NextToken})
		if err != nil {
			return nil, err
		}

		return ListPermissionsResponse{NextToken: next, Permissions: selected}, nil
	})
}
