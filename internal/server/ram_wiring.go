package server

import (
	"context"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/organizations"
	"github.com/sivchari/kumo/internal/service/ram"
)

// wireRAMToOrganizations lets RAM treat the accounts of the organization as
// internal principals.
func wireRAMToOrganizations(registry *service.Registry) {
	ramSvc, ok := registry.Get("ram")
	if !ok {
		return
	}

	organizationsSvc, ok := registry.Get("organizations")
	if !ok {
		return
	}

	ramTyped, ok := ramSvc.(*ram.Service)
	if !ok {
		return
	}

	organizationsTyped, ok := organizationsSvc.(*organizations.Service)
	if !ok {
		return
	}

	ramTyped.SetOrganization(&ramOrganization{storage: organizationsTyped.Storage()})
}

// ramOrganization adapts the Organizations storage to ram.Organization.
type ramOrganization struct {
	storage organizations.Storage
}

// HasAccount reports whether the account is in the organization. There is none
// to be in until one has been created.
func (o *ramOrganization) HasAccount(ctx context.Context, accountID string) bool {
	_, err := o.storage.DescribeAccount(ctx, accountID)

	return err == nil
}
