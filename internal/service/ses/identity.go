package ses

import (
	"cmp"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service/sesv2"
)

// The types ListIdentities takes in IdentityType.
const (
	identityTypeAddress = "EmailAddress"
	identityTypeDomain  = "Domain"
)

const (
	verificationSuccess = "Success"
	paramDomain         = "Domain"
)

// statisticsPeriod is how far back GetSendStatistics looks, and statisticsStep
// the length of one of its points.
const (
	statisticsPeriod = 14 * 24 * time.Hour
	statisticsStep   = 15 * time.Minute
)

// VerifyDomainIdentity handles the VerifyDomainIdentity action. The domain is
// verified at once.
func (s *Service) VerifyDomainIdentity(w http.ResponseWriter, r *http.Request) {
	domain, ok := s.addDomain(w, r)
	if !ok {
		return
	}

	writeResult(w, "VerifyDomainIdentity", XMLVerifyDomainIdentityResult{VerificationToken: sesv2.VerificationToken(domain)})
}

// VerifyDomainDkim handles the VerifyDomainDkim action, which makes the domain
// an identity if it is none.
func (s *Service) VerifyDomainDkim(w http.ResponseWriter, r *http.Request) {
	domain, ok := s.addDomain(w, r)
	if !ok {
		return
	}

	identity, err := s.storage.Account().GetEmailIdentity(r.Context(), domain)
	if err != nil {
		writeStorageError(w, err, errorCodes{})

		return
	}

	result := XMLVerifyDomainDkimResult{}
	if dkim := identity.DkimAttributes; dkim != nil {
		result.DkimTokens.Member = dkim.Tokens
	}

	writeResult(w, "VerifyDomainDkim", result)
}

// addDomain makes the domain of the request an identity and returns it, or
// answers the request.
func (s *Service) addDomain(w http.ResponseWriter, r *http.Request) (string, bool) {
	p, ok := readParams(w, r)
	if !ok {
		return "", false
	}

	domain := p.text(paramDomain)
	if domain == "" || strings.Contains(domain, "@") {
		writeError(w, errInvalidParameter, "Domain must name a domain", http.StatusBadRequest)

		return "", false
	}

	if err := s.storage.VerifyEmailIdentity(r.Context(), domain); err != nil {
		writeStorageError(w, err, errorCodes{})

		return "", false
	}

	return domain, true
}

// GetIdentityVerificationAttributes handles the
// GetIdentityVerificationAttributes action.
func (s *Service) GetIdentityVerificationAttributes(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	result := XMLGetIdentityVerificationAttributesResult{}

	for _, identity := range s.identities(r, p.list("Identities")) {
		value := XMLVerificationAttributeValue{VerificationStatus: verificationSuccess}
		if !strings.Contains(identity.IdentityName, "@") {
			value.VerificationToken = sesv2.VerificationToken(identity.IdentityName)
		}

		result.VerificationAttributes.Entry = append(result.VerificationAttributes.Entry,
			XMLVerificationEntry{Key: identity.IdentityName, Value: value})
	}

	writeResult(w, "GetIdentityVerificationAttributes", result)
}

// GetIdentityDkimAttributes handles the GetIdentityDkimAttributes action.
func (s *Service) GetIdentityDkimAttributes(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	result := XMLGetIdentityDkimAttributesResult{}

	for _, identity := range s.identities(r, p.list("Identities")) {
		value := XMLDkimAttributeValue{DkimVerificationStatus: verificationSuccess}
		if dkim := identity.DkimAttributes; dkim != nil {
			value.DkimEnabled = dkim.SigningEnabled

			// Only a domain has records to publish.
			if !strings.Contains(identity.IdentityName, "@") {
				value.DkimTokens = &XMLStringList{Member: dkim.Tokens}
			}
		}

		result.DkimAttributes.Entry = append(result.DkimAttributes.Entry,
			XMLDkimEntry{Key: identity.IdentityName, Value: value})
	}

	writeResult(w, "GetIdentityDkimAttributes", result)
}

// identities returns those of names that are identities, once each and in the
// order of names.
func (s *Service) identities(r *http.Request, names []string) []*sesv2.EmailIdentity {
	var found []*sesv2.EmailIdentity

	for i, name := range names {
		if slices.Contains(names[:i], name) {
			continue
		}

		if identity, err := s.storage.Account().GetEmailIdentity(r.Context(), name); err == nil {
			found = append(found, identity)
		}
	}

	return found
}

// ListIdentities handles the ListIdentities action.
func (s *Service) ListIdentities(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	names, err := s.storage.ListIdentities(r.Context())
	if err != nil {
		writeStorageError(w, err, errorCodes{})

		return
	}

	if kind := p.text("IdentityType"); kind == identityTypeAddress || kind == identityTypeDomain {
		names = slices.DeleteFunc(names, func(name string) bool {
			return strings.Contains(name, "@") != (kind == identityTypeAddress)
		})
	}

	size := cmp.Or(p.count(paramMaxItems, maxItems), maxItems)

	page, next, err := sesv2.Paginate(names, func(name string) string { return name }, p.text(paramNextToken), int(size))
	if err != nil {
		writeStorageError(w, err, errorCodes{})

		return
	}

	writeResult(w, "ListIdentities", XMLListIdentitiesResult{Identities: XMLStringList{Member: page}, NextToken: next})
}

// GetSendQuota handles the GetSendQuota action.
func (s *Service) GetSendQuota(w http.ResponseWriter, r *http.Request) {
	account, err := s.storage.Account().GetAccount(r.Context())
	if err != nil {
		writeStorageError(w, err, errorCodes{})

		return
	}

	writeResult(w, "GetSendQuota", XMLGetSendQuotaResult{
		Max24HourSend:   account.SendQuota.Max24HourSend,
		MaxSendRate:     account.SendQuota.MaxSendRate,
		SentLast24Hours: account.SendQuota.SentLast24Hours,
	})
}

// GetSendStatistics handles the GetSendStatistics action. Every message is an
// attempt that neither bounced nor was rejected.
func (s *Service) GetSendStatistics(w http.ResponseWriter, r *http.Request) {
	sent, err := s.storage.Account().GetSentEmails(r.Context())
	if err != nil {
		writeStorageError(w, err, errorCodes{})

		return
	}

	attempts := make(map[time.Time]int)
	since := time.Now().Add(-statisticsPeriod)

	for _, email := range sent {
		if email.SentAt.After(since) {
			attempts[email.SentAt.UTC().Truncate(statisticsStep)] += sesv2.RecipientCount(email)
		}
	}

	result := XMLGetSendStatisticsResult{}
	for _, start := range slices.SortedFunc(maps.Keys(attempts), time.Time.Compare) {
		result.SendDataPoints.Member = append(result.SendDataPoints.Member,
			XMLSendDataPoint{Timestamp: start.Format(time.RFC3339), DeliveryAttempts: attempts[start]})
	}

	writeResult(w, "GetSendStatistics", result)
}
