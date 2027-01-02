package sesv2

import "net/http"

// Each of these operations replaces one group of the options of a
// configuration set.

// PutConfigurationSetSendingOptions handles the
// PutConfigurationSetSendingOptions operation.
func (s *Service) PutConfigurationSetSendingOptions(w http.ResponseWriter, r *http.Request) {
	var req SendingOptions

	s.putConfigurationSetOptions(w, r, &req, func(set *ConfigurationSet) { set.SendingOptions = &req })
}

// PutConfigurationSetDeliveryOptions handles the
// PutConfigurationSetDeliveryOptions operation.
func (s *Service) PutConfigurationSetDeliveryOptions(w http.ResponseWriter, r *http.Request) {
	var req DeliveryOptions

	s.putConfigurationSetOptions(w, r, &req, func(set *ConfigurationSet) { set.DeliveryOptions = &req })
}

// PutConfigurationSetReputationOptions handles the
// PutConfigurationSetReputationOptions operation.
func (s *Service) PutConfigurationSetReputationOptions(w http.ResponseWriter, r *http.Request) {
	var req ReputationOptions

	s.putConfigurationSetOptions(w, r, &req, func(set *ConfigurationSet) {
		if set.ReputationOptions != nil {
			req.LastFreshStart = set.ReputationOptions.LastFreshStart
		}

		set.ReputationOptions = &req
	})
}

// PutConfigurationSetSuppressionOptions handles the
// PutConfigurationSetSuppressionOptions operation.
func (s *Service) PutConfigurationSetSuppressionOptions(w http.ResponseWriter, r *http.Request) {
	var req SuppressionOptions

	s.putConfigurationSetOptions(w, r, &req, func(set *ConfigurationSet) { set.SuppressionOptions = &req })
}

// PutConfigurationSetTrackingOptions handles the
// PutConfigurationSetTrackingOptions operation. Without a redirect domain the
// set has no tracking options.
func (s *Service) PutConfigurationSetTrackingOptions(w http.ResponseWriter, r *http.Request) {
	var req TrackingOptions

	s.putConfigurationSetOptions(w, r, &req, func(set *ConfigurationSet) {
		set.TrackingOptions = nil
		if req.CustomRedirectDomain != "" {
			set.TrackingOptions = &req
		}
	})
}

// PutConfigurationSetVdmOptions handles the PutConfigurationSetVdmOptions
// operation.
func (s *Service) PutConfigurationSetVdmOptions(w http.ResponseWriter, r *http.Request) {
	var req PutVdmOptionsRequest

	s.putConfigurationSetOptions(w, r, &req, func(set *ConfigurationSet) { set.VdmOptions = req.VdmOptions })
}

// PutConfigurationSetArchivingOptions handles the
// PutConfigurationSetArchivingOptions operation.
func (s *Service) PutConfigurationSetArchivingOptions(w http.ResponseWriter, r *http.Request) {
	var req ArchivingOptions

	s.putConfigurationSetOptions(w, r, &req, func(set *ConfigurationSet) { set.ArchivingOptions = &req })
}

// putConfigurationSetOptions reads the request into req and then lets change
// set it on the set that the path names.
func (s *Service) putConfigurationSetOptions(w http.ResponseWriter, r *http.Request, req any, change func(*ConfigurationSet)) {
	if !readRequest(w, r, req) {
		return
	}

	err := s.storage.UpdateConfigurationSet(r.Context(), r.PathValue("configurationSetName"), func(set *ConfigurationSet) error {
		change(set)

		return nil
	})
	if err != nil {
		writeStorageError(w, err)

		return
	}

	w.WriteHeader(http.StatusOK)
}
