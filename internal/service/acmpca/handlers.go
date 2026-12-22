package acmpca

import "net/http"

// operations maps each AWS Private CA operation name to its handler.
func (s *Service) operations() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"CreateCertificateAuthority":              s.CreateCertificateAuthority,
		"DescribeCertificateAuthority":            s.DescribeCertificateAuthority,
		"ListCertificateAuthorities":              s.ListCertificateAuthorities,
		"UpdateCertificateAuthority":              s.UpdateCertificateAuthority,
		"DeleteCertificateAuthority":              s.DeleteCertificateAuthority,
		"RestoreCertificateAuthority":             s.RestoreCertificateAuthority,
		"GetCertificateAuthorityCsr":              s.GetCertificateAuthorityCsr,
		"ImportCertificateAuthorityCertificate":   s.ImportCertificateAuthorityCertificate,
		"GetCertificateAuthorityCertificate":      s.GetCertificateAuthorityCertificate,
		"IssueCertificate":                        s.IssueCertificate,
		"GetCertificate":                          s.GetCertificate,
		"RevokeCertificate":                       s.RevokeCertificate,
		"CreateCertificateAuthorityAuditReport":   s.CreateCertificateAuthorityAuditReport,
		"DescribeCertificateAuthorityAuditReport": s.DescribeCertificateAuthorityAuditReport,
		"CreatePermission":                        s.CreatePermission,
		"DeletePermission":                        s.DeletePermission,
		"ListPermissions":                         s.ListPermissions,
		"PutPolicy":                               s.PutPolicy,
		"GetPolicy":                               s.GetPolicy,
		"DeletePolicy":                            s.DeletePolicy,
		"TagCertificateAuthority":                 s.TagCertificateAuthority,
		"UntagCertificateAuthority":               s.UntagCertificateAuthority,
		"ListTags":                                s.ListTags,
	}
}

// CreateCertificateAuthority handles the CreateCertificateAuthority operation.
func (s *Service) CreateCertificateAuthority(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.CreateCertificateAuthority)
}

// DescribeCertificateAuthority handles the DescribeCertificateAuthority operation.
func (s *Service) DescribeCertificateAuthority(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.DescribeCertificateAuthority)
}

// ListCertificateAuthorities handles the ListCertificateAuthorities operation.
func (s *Service) ListCertificateAuthorities(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.ListCertificateAuthorities)
}

// UpdateCertificateAuthority handles the UpdateCertificateAuthority operation.
func (s *Service) UpdateCertificateAuthority(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.UpdateCertificateAuthority)
}

// DeleteCertificateAuthority handles the DeleteCertificateAuthority operation.
func (s *Service) DeleteCertificateAuthority(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.DeleteCertificateAuthority)
}

// RestoreCertificateAuthority handles the RestoreCertificateAuthority operation.
func (s *Service) RestoreCertificateAuthority(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.RestoreCertificateAuthority)
}

// GetCertificateAuthorityCsr handles the GetCertificateAuthorityCsr operation.
func (s *Service) GetCertificateAuthorityCsr(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.GetCertificateAuthorityCsr)
}

// ImportCertificateAuthorityCertificate handles the ImportCertificateAuthorityCertificate operation.
func (s *Service) ImportCertificateAuthorityCertificate(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.ImportCertificateAuthorityCertificate)
}

// GetCertificateAuthorityCertificate handles the GetCertificateAuthorityCertificate operation.
func (s *Service) GetCertificateAuthorityCertificate(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.GetCertificateAuthorityCertificate)
}

// IssueCertificate handles the IssueCertificate operation.
func (s *Service) IssueCertificate(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.IssueCertificate)
}

// GetCertificate handles the GetCertificate operation.
func (s *Service) GetCertificate(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.GetCertificate)
}

// RevokeCertificate handles the RevokeCertificate operation.
func (s *Service) RevokeCertificate(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.RevokeCertificate)
}

// CreateCertificateAuthorityAuditReport handles the CreateCertificateAuthorityAuditReport operation.
func (s *Service) CreateCertificateAuthorityAuditReport(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.CreateCertificateAuthorityAuditReport)
}

// DescribeCertificateAuthorityAuditReport handles the DescribeCertificateAuthorityAuditReport operation.
func (s *Service) DescribeCertificateAuthorityAuditReport(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.DescribeCertificateAuthorityAuditReport)
}

// CreatePermission handles the CreatePermission operation.
func (s *Service) CreatePermission(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.CreatePermission)
}

// DeletePermission handles the DeletePermission operation.
func (s *Service) DeletePermission(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.DeletePermission)
}

// ListPermissions handles the ListPermissions operation.
func (s *Service) ListPermissions(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.ListPermissions)
}

// PutPolicy handles the PutPolicy operation.
func (s *Service) PutPolicy(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.PutPolicy)
}

// GetPolicy handles the GetPolicy operation.
func (s *Service) GetPolicy(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.GetPolicy)
}

// DeletePolicy handles the DeletePolicy operation.
func (s *Service) DeletePolicy(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.DeletePolicy)
}

// TagCertificateAuthority handles the TagCertificateAuthority operation.
func (s *Service) TagCertificateAuthority(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.TagCertificateAuthority)
}

// UntagCertificateAuthority handles the UntagCertificateAuthority operation.
func (s *Service) UntagCertificateAuthority(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.UntagCertificateAuthority)
}

// ListTags handles the ListTags operation.
func (s *Service) ListTags(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.storage.ListTags)
}
