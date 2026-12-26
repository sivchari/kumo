package ram

import (
	"net/http"
	"slices"

	"github.com/sivchari/kumo/internal/service"
)

const (
	resourceAvailable = "AVAILABLE"
	regionScopeAll    = "ALL"
	regionScopeLocal  = "REGIONAL"
	regionScopeGlobal = "GLOBAL"
)

func toAssociation(share *Share, a *Association) ResourceShareAssociation {
	return ResourceShareAssociation{
		AssociatedEntity:  a.Entity,
		AssociationType:   a.Type,
		CreationTime:      epoch(a.CreatedAt),
		External:          a.External,
		LastUpdatedTime:   epoch(a.UpdatedAt),
		ResourceShareARN:  share.ARN,
		ResourceShareName: share.Name,
		Status:            a.Status,
	}
}

// changeAssociations handles AssociateResourceShare and
// DisassociateResourceShare.
func (s *Service) changeAssociations(
	w http.ResponseWriter, r *http.Request, operation string,
	change func(arn string, entities []entity) (Share, *Error),
) {
	serve(w, r, func(req *AssociationRequest) (any, *Error) {
		return s.once(operation, req.ClientToken, req, func(token string) (any, *Error) {
			if err := checkShareARN(req.ResourceShareARN); err != nil {
				return nil, err
			}

			entities, err := entitiesOf(req.Principals, req.ResourceARNs, req.Sources, service.AccountID())
			if err != nil {
				return nil, err
			}

			if len(entities) == 0 {
				return nil, newError(errInvalidParameter, "Specify principals, resourceArns or sources.")
			}

			share, err := change(req.ResourceShareARN, entities)
			if err != nil {
				return nil, err
			}

			out := AssociationResponse{ClientToken: token}

			for _, e := range entities {
				if a := share.find(e); a != nil {
					out.ResourceShareAssociations = append(out.ResourceShareAssociations, toAssociation(&share, a))
				}
			}

			return out, nil
		})
	})
}

// AssociateResourceShare handles POST /associateresourceshare.
func (s *Service) AssociateResourceShare(w http.ResponseWriter, r *http.Request) {
	s.changeAssociations(w, r, "AssociateResourceShare", s.storage.AssociateResourceShare)
}

// DisassociateResourceShare handles POST /disassociateresourceshare.
func (s *Service) DisassociateResourceShare(w http.ResponseWriter, r *http.Request) {
	s.changeAssociations(w, r, "DisassociateResourceShare", s.storage.DisassociateResourceShare)
}

func checkAssociationFilters(req *GetResourceShareAssociationsRequest) *Error {
	statuses := []string{
		"", "ASSOCIATING", statusAssociated, "FAILED", "DISASSOCIATING",
		statusDisassociated, "SUSPENDED", "SUSPENDING", "RESTORING",
	}

	switch {
	case !slices.Contains([]string{associationPrincipal, associationResource, associationSource}, req.AssociationType):
		return newError(errInvalidParameter, "associationType is not valid: %s", req.AssociationType)
	case !slices.Contains(statuses, req.AssociationStatus):
		return newError(errInvalidParameter, "associationStatus is not valid: %s", req.AssociationStatus)
	case req.Principal != "" && req.AssociationType != associationPrincipal:
		return newError(errInvalidParameter, "principal requires the association type %s.", associationPrincipal)
	case req.ResourceARN != "" && req.AssociationType != associationResource:
		return newError(errInvalidParameter, "resourceArn requires the association type %s.", associationResource)
	default:
		return nil
	}
}

// matchesAssociation reports whether a passes the filters of the request.
func matchesAssociation(a *Association, req *GetResourceShareAssociationsRequest) bool {
	// At most one of the two entity filters fits the association type.
	wanted := req.Principal + req.ResourceARN

	return a.Type == req.AssociationType &&
		(req.AssociationStatus == "" || a.Status == req.AssociationStatus) &&
		(wanted == "" || a.Entity == wanted)
}

// GetResourceShareAssociations handles POST /getresourceshareassociations.
func (s *Service) GetResourceShareAssociations(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(req *GetResourceShareAssociationsRequest) (any, *Error) {
		if err := checkAssociationFilters(req); err != nil {
			return nil, err
		}

		shares, err := s.selectShares(ownerSelf, req.ResourceShareARNs)
		if err != nil {
			return nil, err
		}

		var found []ResourceShareAssociation

		for i := range shares {
			for j := range shares[i].Associations {
				if a := &shares[i].Associations[j]; matchesAssociation(a, req) {
					found = append(found, toAssociation(&shares[i], a))
				}
			}
		}

		selected, next, err := paginate(found, page{req.MaxResults, req.NextToken})
		if err != nil {
			return nil, err
		}

		return GetResourceShareAssociationsResponse{NextToken: next, ResourceShareAssociations: selected}, nil
	})
}

// associated returns the associations of the type that are in effect.
func (s *Share) associated(associationType string) []Association {
	var out []Association

	for _, a := range s.Associations {
		if a.Type == associationType && a.Status == statusAssociated {
			out = append(out, a)
		}
	}

	return out
}

// hasEntity reports whether the entity of the type is associated.
func (s *Share) hasEntity(associationType, id string) bool {
	return slices.ContainsFunc(s.associated(associationType), func(a Association) bool { return a.Entity == id })
}

// activeShares returns the selected shares that are still sharing.
func (s *Service) activeShares(resourceOwner string, arns []string) ([]Share, *Error) {
	shares, err := s.selectShares(resourceOwner, arns)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(shares, func(share Share) bool { return share.Status != statusActive }), nil
}

// resourceTypeFilter returns the canonical spelling of a resourceType filter,
// which may be empty.
func resourceTypeFilter(resourceType string) (string, *Error) {
	if resourceType == "" {
		return "", nil
	}

	canonical, ok := shareableType(resourceType)
	if !ok {
		return "", newError(errInvalidResourceType, "The resource type is not valid: %s", resourceType)
	}

	return canonical, nil
}

// ListResources handles POST /listresources.
func (s *Service) ListResources(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(req *ListResourcesRequest) (any, *Error) {
		resources, err := s.sharedResources(req)
		if err != nil {
			return nil, err
		}

		selected, next, err := paginate(resources, page{req.MaxResults, req.NextToken})
		if err != nil {
			return nil, err
		}

		return ListResourcesResponse{NextToken: next, Resources: selected}, nil
	})
}

func (s *Service) sharedResources(req *ListResourcesRequest) ([]Resource, *Error) {
	wantType, err := resourceTypeFilter(req.ResourceType)
	if err != nil {
		return nil, err
	}

	if !slices.Contains([]string{"", regionScopeAll, regionScopeLocal, regionScopeGlobal}, req.ResourceRegionScope) {
		return nil, newError(errInvalidParameter, "resourceRegionScope is not valid: %s", req.ResourceRegionScope)
	}

	shares, err := s.activeShares(req.ResourceOwner, req.ResourceShareARNs)
	if err != nil {
		return nil, err
	}

	var resources []Resource

	// Every shareable type is regional.
	if req.ResourceRegionScope == regionScopeGlobal {
		return resources, nil
	}

	for i := range shares {
		if req.Principal != "" && !shares[i].hasEntity(associationPrincipal, req.Principal) {
			continue
		}

		for _, a := range shares[i].associated(associationResource) {
			resourceType, _ := resourceTypeOf(a.Entity)
			if (wantType != "" && resourceType != wantType) ||
				(len(req.ResourceARNs) > 0 && !slices.Contains(req.ResourceARNs, a.Entity)) {
				continue
			}

			resources = append(resources, Resource{
				ARN:                 a.Entity,
				CreationTime:        epoch(a.CreatedAt),
				LastUpdatedTime:     epoch(a.UpdatedAt),
				ResourceRegionScope: regionScopeLocal,
				ResourceShareARN:    shares[i].ARN,
				Status:              resourceAvailable,
				Type:                resourceType,
			})
		}
	}

	return resources, nil
}

// ListPrincipals handles POST /listprincipals.
func (s *Service) ListPrincipals(w http.ResponseWriter, r *http.Request) {
	serve(w, r, func(req *ListPrincipalsRequest) (any, *Error) {
		principals, err := s.sharedPrincipals(req)
		if err != nil {
			return nil, err
		}

		selected, next, err := paginate(principals, page{req.MaxResults, req.NextToken})
		if err != nil {
			return nil, err
		}

		return ListPrincipalsResponse{NextToken: next, Principals: selected}, nil
	})
}

func (s *Service) sharedPrincipals(req *ListPrincipalsRequest) ([]Principal, *Error) {
	wantType, err := resourceTypeFilter(req.ResourceType)
	if err != nil {
		return nil, err
	}

	shares, err := s.activeShares(req.ResourceOwner, req.ResourceShareARNs)
	if err != nil {
		return nil, err
	}

	var principals []Principal

	for i := range shares {
		if (req.ResourceARN != "" && !shares[i].hasEntity(associationResource, req.ResourceARN)) ||
			(wantType != "" && !shares[i].hasResourceOfType(wantType)) {
			continue
		}

		for _, a := range shares[i].associated(associationPrincipal) {
			if len(req.Principals) > 0 && !slices.Contains(req.Principals, a.Entity) {
				continue
			}

			principals = append(principals, Principal{
				CreationTime:     epoch(a.CreatedAt),
				External:         a.External,
				ID:               a.Entity,
				LastUpdatedTime:  epoch(a.UpdatedAt),
				ResourceShareARN: shares[i].ARN,
			})
		}
	}

	return principals, nil
}
