package sesv2

import (
	"net/http"

	"github.com/sivchari/kumo/internal/service"
)

// unknownOperation answers a request of SES v2 that kumo does not implement.
// Without it the request would reach S3, whose XML a client of SES cannot read.
// The code is not NotFoundException, which would tell that what the request
// asks about does not exist.
func unknownOperation(w http.ResponseWriter, r *http.Request) {
	writeError(w, errBadRequest, "kumo does not implement "+r.Method+" "+r.URL.Path, http.StatusBadRequest)
}

// registerIdentityRoutes registers the operations on identities.
func (s *Service) registerIdentityRoutes(r service.Router) {
	const identity = "/v2/email/identities/{emailIdentity}"

	r.HandleFunc("POST", "/v2/email/identities", s.CreateEmailIdentity)
	r.HandleFunc("GET", "/v2/email/identities", s.ListEmailIdentities)
	r.HandleFunc("GET", identity, s.GetEmailIdentity)
	r.HandleFunc("DELETE", identity, s.DeleteEmailIdentity)
	r.HandleFunc("PUT", identity+"/mail-from", s.PutEmailIdentityMailFromAttributes)
	r.HandleFunc("PUT", identity+"/feedback", s.PutEmailIdentityFeedbackAttributes)
	r.HandleFunc("PUT", identity+"/configuration-set", s.PutEmailIdentityConfigurationSetAttributes)
	r.HandleFunc("PUT", identity+"/dkim", s.PutEmailIdentityDkimAttributes)
	r.HandleFunc("PUT", identity+"/dkim/signing", s.PutEmailIdentityDkimSigningAttributes)
}

// registerConfigurationSetRoutes registers the operations on configuration
// sets.
func (s *Service) registerConfigurationSetRoutes(r service.Router) {
	const set = "/v2/email/configuration-sets/{configurationSetName}"

	r.HandleFunc("POST", "/v2/email/configuration-sets", s.CreateConfigurationSet)
	r.HandleFunc("GET", "/v2/email/configuration-sets", s.ListConfigurationSets)
	r.HandleFunc("GET", set, s.GetConfigurationSet)
	r.HandleFunc("DELETE", set, s.DeleteConfigurationSet)
	r.HandleFunc("PUT", set+"/sending", s.PutConfigurationSetSendingOptions)
	r.HandleFunc("PUT", set+"/delivery-options", s.PutConfigurationSetDeliveryOptions)
	r.HandleFunc("PUT", set+"/reputation-options", s.PutConfigurationSetReputationOptions)
	r.HandleFunc("PUT", set+"/suppression-options", s.PutConfigurationSetSuppressionOptions)
	r.HandleFunc("PUT", set+"/tracking-options", s.PutConfigurationSetTrackingOptions)
	r.HandleFunc("PUT", set+"/vdm-options", s.PutConfigurationSetVdmOptions)
	r.HandleFunc("PUT", set+"/archiving-options", s.PutConfigurationSetArchivingOptions)

	const destination = set + "/event-destinations/{eventDestinationName}"

	r.HandleFunc("POST", set+"/event-destinations", s.CreateConfigurationSetEventDestination)
	r.HandleFunc("GET", set+"/event-destinations", s.GetConfigurationSetEventDestinations)
	r.HandleFunc("PUT", destination, s.UpdateConfigurationSetEventDestination)
	r.HandleFunc("DELETE", destination, s.DeleteConfigurationSetEventDestination)
}

// registerAccountRoutes registers the operations on the account, its tags,
// suppression list and contact lists.
func (s *Service) registerAccountRoutes(r service.Router) {
	r.HandleFunc("GET", "/v2/email/account", s.GetAccount)
	r.HandleFunc("PUT", "/v2/email/account/suppression", s.PutAccountSuppressionAttributes)

	r.HandleFunc("POST", "/v2/email/tags", s.TagResource)
	r.HandleFunc("GET", "/v2/email/tags", s.ListTagsForResource)
	r.HandleFunc("DELETE", "/v2/email/tags", s.UntagResource)

	const address = "/v2/email/suppression/addresses"

	r.HandleFunc("PUT", address, s.PutSuppressedDestination)
	r.HandleFunc("GET", address, s.ListSuppressedDestinations)
	r.HandleFunc("GET", address+"/{emailAddress}", s.GetSuppressedDestination)
	r.HandleFunc("DELETE", address+"/{emailAddress}", s.DeleteSuppressedDestination)

	const list = "/v2/email/contact-lists/{contactListName}"

	r.HandleFunc("POST", "/v2/email/contact-lists", s.CreateContactList)
	r.HandleFunc("GET", "/v2/email/contact-lists", s.ListContactLists)
	r.HandleFunc("GET", list, s.GetContactList)
	r.HandleFunc("PUT", list, s.UpdateContactList)
	r.HandleFunc("DELETE", list, s.DeleteContactList)
}

// registerMessageRoutes registers the operations on templates and sending.
func (s *Service) registerMessageRoutes(r service.Router) {
	const template = "/v2/email/templates/{templateName}"

	r.HandleFunc("POST", "/v2/email/templates", s.CreateEmailTemplate)
	r.HandleFunc("GET", "/v2/email/templates", s.ListEmailTemplates)
	r.HandleFunc("GET", template, s.GetEmailTemplate)
	r.HandleFunc("PUT", template, s.UpdateEmailTemplate)
	r.HandleFunc("DELETE", template, s.DeleteEmailTemplate)
	r.HandleFunc("POST", template+"/render", s.TestRenderEmailTemplate)

	r.HandleFunc("POST", "/v2/email/outbound-emails", s.SendEmail)
	r.HandleFunc("POST", "/v2/email/outbound-bulk-emails", s.SendBulkEmail)
}
