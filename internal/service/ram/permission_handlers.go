package ram

import (
	"context"
	"net/http"
	"slices"
	"strconv"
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

// checkPermissionVersion rejects versions other than the one the permission
// has.
func checkPermissionVersion(permission *managedPermission, version *int) *Error {
	if version != nil && *version != permission.version {
		return newError(errInvalidParameter, "The permission has no version %d.", *version)
	}

	return nil
}

func toPermissionSummary(p *managedPermission) PermissionSummary {
	return PermissionSummary{
		ARN:                   p.arn(),
		DefaultVersion:        true,
		FeatureSet:            featureSetStandard,
		IsResourceTypeDefault: p.isDefault,
		Name:                  p.name,
		PermissionType:        permissionTypeAWSManaged,
		ResourceType:          p.resourceType,
		Status:                permissionAttachable,
		Version:               strconv.Itoa(p.version),
	}
}

// checkPermissionFilters rejects filter values that RAM does not define.
func checkPermissionFilters(req *ListPermissionsRequest) *Error {
	types := []string{"", permissionTypeAll, permissionTypeAWSManaged, permissionTypeCustomerManaged}
	statuses := []string{"", permissionAttachable, "UNATTACHABLE", "DELETING", statusDeleted, "DEPRECATED"}

	switch {
	case !slices.Contains(types, req.PermissionType):
		return newError(errInvalidParameter, "permissionType is not valid: %s", req.PermissionType)
	case !slices.Contains(statuses, req.PermissionStatus):
		return newError(errInvalidParameter, "permissionStatus is not valid: %s", req.PermissionStatus)
	case !slices.Contains([]string{"", ownerSelf, ownerOtherAccounts}, req.ResourceOwner):
		return newError(errInvalidParameter, "resourceOwner must be %s or %s.", ownerSelf, ownerOtherAccounts)
	default:
		return nil
	}
}

// catalog returns the permissions that pass the filters of the request. All of
// them are attachable and owned by AWS, so none has the calling account or
// another account as its resourceOwner.
func catalog(req *ListPermissionsRequest) []listed[PermissionSummary] {
	if req.PermissionType == permissionTypeCustomerManaged || req.ResourceOwner != "" ||
		(req.PermissionStatus != "" && req.PermissionStatus != permissionAttachable) {
		return nil
	}

	var found []listed[PermissionSummary]

	for i := range managedPermissions {
		p := &managedPermissions[i]
		if req.ResourceType == "" || strings.EqualFold(p.resourceType, req.ResourceType) {
			found = append(found, listed[PermissionSummary]{key: p.name, item: toPermissionSummary(p)})
		}
	}

	return found
}

// ListPermissions handles POST /listpermissions.
func (s *Service) ListPermissions(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(_ context.Context, req *ListPermissionsRequest) (any, *Error) {
		if err := checkPermissionFilters(req); err != nil {
			return nil, err
		}

		page := req.take()

		listing, err := listingID("ListPermissions", req)
		if err != nil {
			return nil, err
		}

		selected, next, err := paginate(catalog(req), listing, page)
		if err != nil {
			return nil, err
		}

		return ListPermissionsResponse{NextToken: next, Permissions: selected}, nil
	})
}

// GetPermission handles POST /getpermission.
func (s *Service) GetPermission(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(_ context.Context, req *GetPermissionRequest) (any, *Error) {
		permission, err := lookupPermission(req.PermissionARN)
		if err != nil {
			return nil, err
		}

		if err := checkPermissionVersion(permission, req.PermissionVersion); err != nil {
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
	change func(ctx context.Context, req *SharePermissionRequest, permission *managedPermission) *Error,
) {
	serve(w, r, func(ctx context.Context, req *SharePermissionRequest) (any, *Error) {
		return s.once(ctx, operation, req.ClientToken, req, func(token string) (any, *Error) {
			if err := checkShareARN(req.ResourceShareARN); err != nil {
				return nil, err
			}

			permission, err := lookupPermission(req.PermissionARN)
			if err != nil {
				return nil, err
			}

			if err := change(ctx, req, permission); err != nil {
				return nil, err
			}

			return ReturnValueResponse{ClientToken: token, ReturnValue: true}, nil
		})
	})
}

// AssociateResourceSharePermission handles POST
// /associateresourcesharepermission.
func (s *Service) AssociateResourceSharePermission(w http.ResponseWriter, r *http.Request) {
	s.changePermission(w, r, operationAssociatePermission,
		func(ctx context.Context, req *SharePermissionRequest, permission *managedPermission) *Error {
			if err := checkPermissionVersion(permission, req.PermissionVersion); err != nil {
				return err
			}

			return s.storage.AssociateResourceSharePermission(ctx, req.ResourceShareARN, permission, req.Replace)
		})
}

// DisassociateResourceSharePermission handles POST
// /disassociateresourcesharepermission.
func (s *Service) DisassociateResourceSharePermission(w http.ResponseWriter, r *http.Request) {
	s.changePermission(w, r, operationDisassociatePermission,
		func(ctx context.Context, req *SharePermissionRequest, permission *managedPermission) *Error {
			return s.storage.DisassociateResourceSharePermission(ctx, req.ResourceShareARN, permission)
		})
}

// sharePermissions returns the permissions attached to the share.
func sharePermissions(share *Share) []listed[PermissionSummary] {
	var found []listed[PermissionSummary]

	for _, attached := range share.Permissions {
		permission, ok := findPermission(attached.ARN)
		if !ok {
			continue
		}

		summary := toPermissionSummary(permission)
		summary.Status, summary.LastUpdatedTime = statusAssociated, epoch(attached.UpdatedAt)
		found = append(found, listed[PermissionSummary]{key: permission.name, item: summary})
	}

	return found
}

// ListResourceSharePermissions handles POST /listresourcesharepermissions.
func (s *Service) ListResourceSharePermissions(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(ctx context.Context, req *ListResourceSharePermissionsRequest) (any, *Error) {
		if err := checkShareARN(req.ResourceShareARN); err != nil {
			return nil, err
		}

		share, err := s.storage.Share(ctx, req.ResourceShareARN)
		if err != nil {
			return nil, err
		}

		page := req.take()

		listing, err := listingID("ListResourceSharePermissions", req)
		if err != nil {
			return nil, err
		}

		selected, next, err := paginate(sharePermissions(&share), listing, page)
		if err != nil {
			return nil, err
		}

		return ListPermissionsResponse{NextToken: next, Permissions: selected}, nil
	})
}
