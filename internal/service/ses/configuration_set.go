package ses

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service/sesv2"
)

// The names DescribeConfigurationSet takes in ConfigurationSetAttributeNames.
const (
	attributeDeliveryOptions   = "deliveryOptions"
	attributeReputationOptions = "reputationOptions"
	attributeTrackingOptions   = "trackingOptions"
)

// The TLS policies of SES v1 are those of v2 in another spelling.
const (
	tlsRequire  = "Require"
	tlsOptional = "Optional"
)

const (
	errTrackingOptionsExist   = "TrackingOptionsAlreadyExistsException"
	errTrackingOptionsMissing = "TrackingOptionsDoesNotExistException"
)

// Names of the fields of a request.
const (
	paramConfigurationSetName = "ConfigurationSetName"
	paramNextToken            = "NextToken"
	paramMaxItems             = "MaxItems"
	paramEnabled              = "Enabled"
	paramRedirectDomain       = "TrackingOptions.CustomRedirectDomain"
)

// maxItems is the most a list of SES v1 returns at once.
const maxItems = 1000

func configurationSetCodes() errorCodes {
	return errorCodes{notFound: "ConfigurationSetDoesNotExist", alreadyExists: "ConfigurationSetAlreadyExists"}
}

// CreateConfigurationSet handles the CreateConfigurationSet action.
func (s *Service) CreateConfigurationSet(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	name := p.text("ConfigurationSet.Name")
	if name == "" {
		writeError(w, errInvalidParameter, "ConfigurationSet.Name is required", http.StatusBadRequest)

		return
	}

	create := &sesv2.CreateConfigurationSetRequest{ConfigurationSetName: name}
	if _, err := s.storage.Account().CreateConfigurationSet(r.Context(), create); err != nil {
		writeStorageError(w, err, configurationSetCodes())

		return
	}

	writeEmptyResult(w, "CreateConfigurationSet")
}

// DeleteConfigurationSet handles the DeleteConfigurationSet action.
func (s *Service) DeleteConfigurationSet(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	if err := s.storage.Account().DeleteConfigurationSet(r.Context(), p.text(paramConfigurationSetName)); err != nil {
		writeStorageError(w, err, configurationSetCodes())

		return
	}

	writeEmptyResult(w, "DeleteConfigurationSet")
}

// ListConfigurationSets handles the ListConfigurationSets action.
func (s *Service) ListConfigurationSets(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	names, next, err := s.storage.Account().ListConfigurationSets(r.Context(), p.text(paramNextToken), p.count(paramMaxItems, maxItems))
	if err != nil {
		writeStorageError(w, err, configurationSetCodes())

		return
	}

	result := XMLListConfigurationSetsResult{NextToken: next}
	for _, name := range names {
		result.ConfigurationSets.Member = append(result.ConfigurationSets.Member, XMLConfigurationSet{Name: name})
	}

	writeResult(w, "ListConfigurationSets", result)
}

// DescribeConfigurationSet handles the DescribeConfigurationSet action.
func (s *Service) DescribeConfigurationSet(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	set, err := s.storage.Account().GetConfigurationSet(r.Context(), p.text(paramConfigurationSetName))
	if err != nil {
		writeStorageError(w, err, configurationSetCodes())

		return
	}

	writeResult(w, "DescribeConfigurationSet", describe(set, p.list("ConfigurationSetAttributeNames")))
}

// describe returns the set with the attributes that names asks for.
func describe(set *sesv2.ConfigurationSet, names []string) XMLDescribeConfigurationSetResult {
	result := XMLDescribeConfigurationSetResult{ConfigurationSet: XMLConfigurationSet{Name: set.Name}}

	if slices.Contains(names, attributeDeliveryOptions) && set.DeliveryOptions != nil && set.DeliveryOptions.TLSPolicy != "" {
		result.DeliveryOptions = &XMLDeliveryOptions{TLSPolicy: tlsOptional}

		if strings.EqualFold(set.DeliveryOptions.TLSPolicy, tlsRequire) {
			result.DeliveryOptions.TLSPolicy = tlsRequire
		}
	}

	if slices.Contains(names, attributeTrackingOptions) && set.TrackingOptions != nil {
		result.TrackingOptions = &XMLTrackingOptions{CustomRedirectDomain: set.TrackingOptions.CustomRedirectDomain}
	}

	if slices.Contains(names, attributeReputationOptions) {
		result.ReputationOptions = reputationOptions(set)
	}

	if slices.Contains(names, attributeEventDestinations) {
		result.EventDestinations = describeEventDestinations(set.EventDestinations)
	}

	return result
}

func reputationOptions(set *sesv2.ConfigurationSet) *XMLReputationOptions {
	options := &XMLReputationOptions{
		SendingEnabled: set.SendingOptions == nil || set.SendingOptions.SendingEnabled,
	}

	if reputation := set.ReputationOptions; reputation != nil {
		options.ReputationMetricsEnabled = reputation.ReputationMetricsEnabled
		if reputation.LastFreshStart != nil {
			options.LastFreshStart = reputation.LastFreshStart.UTC().Format(time.RFC3339)
		}
	}

	return options
}

// PutConfigurationSetDeliveryOptions handles the
// PutConfigurationSetDeliveryOptions action.
func (s *Service) PutConfigurationSetDeliveryOptions(w http.ResponseWriter, r *http.Request) {
	s.updateConfigurationSet(w, r, "PutConfigurationSetDeliveryOptions", func(set *sesv2.ConfigurationSet, p params) error {
		if set.DeliveryOptions == nil {
			set.DeliveryOptions = &sesv2.DeliveryOptions{}
		}

		set.DeliveryOptions.TLSPolicy = strings.ToUpper(p.text("DeliveryOptions.TlsPolicy"))

		return nil
	})
}

// UpdateConfigurationSetSendingEnabled handles the
// UpdateConfigurationSetSendingEnabled action.
func (s *Service) UpdateConfigurationSetSendingEnabled(w http.ResponseWriter, r *http.Request) {
	s.updateConfigurationSet(w, r, "UpdateConfigurationSetSendingEnabled", func(set *sesv2.ConfigurationSet, p params) error {
		set.SendingOptions = &sesv2.SendingOptions{SendingEnabled: p.flag(paramEnabled)}

		return nil
	})
}

// UpdateConfigurationSetReputationMetricsEnabled handles the
// UpdateConfigurationSetReputationMetricsEnabled action.
func (s *Service) UpdateConfigurationSetReputationMetricsEnabled(w http.ResponseWriter, r *http.Request) {
	s.updateConfigurationSet(w, r, "UpdateConfigurationSetReputationMetricsEnabled", func(set *sesv2.ConfigurationSet, p params) error {
		if set.ReputationOptions == nil {
			set.ReputationOptions = &sesv2.ReputationOptions{}
		}

		set.ReputationOptions.ReputationMetricsEnabled = p.flag(paramEnabled)

		return nil
	})
}

// CreateConfigurationSetTrackingOptions handles the
// CreateConfigurationSetTrackingOptions action.
func (s *Service) CreateConfigurationSetTrackingOptions(w http.ResponseWriter, r *http.Request) {
	s.updateConfigurationSet(w, r, "CreateConfigurationSetTrackingOptions", func(set *sesv2.ConfigurationSet, p params) error {
		if set.TrackingOptions != nil {
			return &Error{Code: errTrackingOptionsExist, Message: "The configuration set already has tracking options"}
		}

		set.TrackingOptions = &sesv2.TrackingOptions{CustomRedirectDomain: p.text(paramRedirectDomain)}

		return nil
	})
}

// UpdateConfigurationSetTrackingOptions handles the
// UpdateConfigurationSetTrackingOptions action.
func (s *Service) UpdateConfigurationSetTrackingOptions(w http.ResponseWriter, r *http.Request) {
	s.updateConfigurationSet(w, r, "UpdateConfigurationSetTrackingOptions", func(set *sesv2.ConfigurationSet, p params) error {
		if set.TrackingOptions == nil {
			return trackingOptionsMissing()
		}

		set.TrackingOptions.CustomRedirectDomain = p.text(paramRedirectDomain)

		return nil
	})
}

// DeleteConfigurationSetTrackingOptions handles the
// DeleteConfigurationSetTrackingOptions action.
func (s *Service) DeleteConfigurationSetTrackingOptions(w http.ResponseWriter, r *http.Request) {
	s.updateConfigurationSet(w, r, "DeleteConfigurationSetTrackingOptions", func(set *sesv2.ConfigurationSet, _ params) error {
		if set.TrackingOptions == nil {
			return trackingOptionsMissing()
		}

		set.TrackingOptions = nil

		return nil
	})
}

func trackingOptionsMissing() error {
	return &Error{Code: errTrackingOptionsMissing, Message: "The configuration set has no tracking options"}
}

// updateConfigurationSet applies change to the set that r names and answers
// action.
func (s *Service) updateConfigurationSet(w http.ResponseWriter, r *http.Request, action string, change func(*sesv2.ConfigurationSet, params) error) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	err := s.storage.Account().UpdateConfigurationSet(r.Context(), p.text(paramConfigurationSetName), func(set *sesv2.ConfigurationSet) error {
		return change(set, p)
	})
	if err != nil {
		writeStorageError(w, err, configurationSetCodes())

		return
	}

	writeEmptyResult(w, action)
}
