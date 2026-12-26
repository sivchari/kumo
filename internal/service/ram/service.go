// Package ram emulates AWS Resource Access Manager (RAM).
package ram

import (
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/sivchari/kumo/internal/service"
)

// serviceName is the registry name, snapshot name and SigV4 signing name.
const serviceName = "ram"

var (
	_ service.Service      = (*Service)(nil)
	_ service.SigV4Service = (*Service)(nil)
	_ io.Closer            = (*Service)(nil)
)

func init() {
	var opts []Option
	if dir := os.Getenv("KUMO_DATA_DIR"); dir != "" {
		opts = append(opts, WithDataDir(dir))
	}

	service.Register(New(NewMemoryStorage(opts...)))
}

// Service implements the AWS RAM service.
type Service struct {
	storage Storage

	// tokenMu is held while a request with a client token is looked up,
	// performed and remembered, so that concurrent retries run it once.
	tokenMu sync.Mutex
}

// New creates a new AWS RAM service.
func New(storage Storage) *Service {
	return &Service{storage: storage}
}

// Name returns the service name.
func (s *Service) Name() string {
	return serviceName
}

// SigningName returns the SigV4 credential scope service name of RAM.
func (s *Service) SigningName() string {
	return serviceName
}

// RegisterRoutes registers the AWS RAM REST routes.
func (s *Service) RegisterRoutes(r service.Router) {
	r.HandleFunc("POST", "/createresourceshare", s.CreateResourceShare)
	r.HandleFunc("POST", "/getresourceshares", s.GetResourceShares)
	r.HandleFunc("POST", "/updateresourceshare", s.UpdateResourceShare)
	r.HandleFunc("DELETE", "/deleteresourceshare", s.DeleteResourceShare)

	r.HandleFunc("POST", "/associateresourceshare", s.AssociateResourceShare)
	r.HandleFunc("POST", "/disassociateresourceshare", s.DisassociateResourceShare)
	r.HandleFunc("POST", "/getresourceshareassociations", s.GetResourceShareAssociations)
	r.HandleFunc("POST", "/listresources", s.ListResources)
	r.HandleFunc("POST", "/listprincipals", s.ListPrincipals)

	r.HandleFunc("POST", "/tagresource", s.TagResource)
	r.HandleFunc("POST", "/untagresource", s.UntagResource)

	r.HandleFunc("POST", "/listpermissions", s.ListPermissions)
	r.HandleFunc("POST", "/getpermission", s.GetPermission)
	r.HandleFunc("POST", "/associateresourcesharepermission", s.AssociateResourceSharePermission)
	r.HandleFunc("POST", "/disassociateresourcesharepermission", s.DisassociateResourceSharePermission)
	r.HandleFunc("POST", "/listresourcesharepermissions", s.ListResourceSharePermissions)
}

// Close saves the storage state if persistence is enabled.
func (s *Service) Close() error {
	if c, ok := s.storage.(io.Closer); ok {
		if err := c.Close(); err != nil {
			return fmt.Errorf("failed to close storage: %w", err)
		}
	}

	return nil
}

// Meta returns the service's documentation metadata.
func (s *Service) Meta() service.Meta {
	return service.Meta{
		Display:     "RAM",
		Category:    "Security & Identity",
		Description: "Resource sharing across accounts",
	}
}
