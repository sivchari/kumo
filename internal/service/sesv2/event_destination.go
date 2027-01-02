package sesv2

import (
	"net/http"
	"slices"
)

// The type of the event of a message that SES took. The other types tell what
// happened to a message afterwards, of which kumo, delivering none, has none.
const eventTypeSend = "SEND"

// eventTypes returns the types of events a destination can ask for.
func eventTypes() []string {
	return []string{eventTypeSend, "REJECT", "BOUNCE", "COMPLAINT", "DELIVERY", "OPEN", "CLICK", "RENDERING_FAILURE", "DELIVERY_DELAY", "SUBSCRIPTION"}
}

// AddEventDestination adds destination to the set, which must have none of its
// name.
func (s *ConfigurationSet) AddEventDestination(destination *EventDestination) error {
	if err := checkEventDestination(destination); err != nil {
		return err
	}

	if s.eventDestinationIndex(destination.Name) >= 0 {
		return &IdentityError{Code: errAlreadyExists, Message: "The event destination already exists"}
	}

	s.EventDestinations = append(s.EventDestinations, destination)

	return nil
}

// ReplaceEventDestination replaces the destination of the set that has the name
// of destination.
func (s *ConfigurationSet) ReplaceEventDestination(destination *EventDestination) error {
	i := s.eventDestinationIndex(destination.Name)
	if i < 0 {
		return eventDestinationNotExist()
	}

	if err := checkEventDestination(destination); err != nil {
		return err
	}

	s.EventDestinations[i] = destination

	return nil
}

// RemoveEventDestination removes the destination name from the set.
func (s *ConfigurationSet) RemoveEventDestination(name string) error {
	i := s.eventDestinationIndex(name)
	if i < 0 {
		return eventDestinationNotExist()
	}

	s.EventDestinations = slices.Delete(s.EventDestinations, i, i+1)

	return nil
}

func (s *ConfigurationSet) eventDestinationIndex(name string) int {
	return slices.IndexFunc(s.EventDestinations, func(d *EventDestination) bool { return d.Name == name })
}

func eventDestinationNotExist() error {
	return &IdentityError{Code: errNotFound, Message: "The event destination does not exist"}
}

// checkEventDestination returns an error unless d has a name, types of events
// and one place to send them to.
func checkEventDestination(d *EventDestination) error {
	places := 0

	for _, given := range []bool{
		d.SnsDestination != nil, d.EventBridgeDestination != nil, d.KinesisFirehoseDestination != nil,
		d.CloudWatchDestination != nil, d.PinpointDestination != nil,
	} {
		if given {
			places++
		}
	}

	unknown := func(eventType string) bool { return !slices.Contains(eventTypes(), eventType) }

	switch {
	case d.Name == "":
		return &IdentityError{Code: errBadRequest, Message: "EventDestinationName is required"}
	case len(d.MatchingEventTypes) == 0 || slices.ContainsFunc(d.MatchingEventTypes, unknown):
		return &IdentityError{Code: errBadRequest, Message: "MatchingEventTypes must list types of events"}
	case places != 1:
		return &IdentityError{Code: errBadRequest, Message: "An event destination has exactly one destination"}
	}

	return nil
}

// CreateConfigurationSetEventDestination handles the
// CreateConfigurationSetEventDestination operation.
func (s *Service) CreateConfigurationSetEventDestination(w http.ResponseWriter, r *http.Request) {
	var req EventDestinationRequest
	if !readRequest(w, r, &req) {
		return
	}

	s.updateEventDestinations(w, r, func(set *ConfigurationSet) error {
		return set.AddEventDestination(req.destination(req.EventDestinationName))
	})
}

// UpdateConfigurationSetEventDestination handles the
// UpdateConfigurationSetEventDestination operation.
func (s *Service) UpdateConfigurationSetEventDestination(w http.ResponseWriter, r *http.Request) {
	var req EventDestinationRequest
	if !readRequest(w, r, &req) {
		return
	}

	s.updateEventDestinations(w, r, func(set *ConfigurationSet) error {
		return set.ReplaceEventDestination(req.destination(r.PathValue("eventDestinationName")))
	})
}

// DeleteConfigurationSetEventDestination handles the
// DeleteConfigurationSetEventDestination operation.
func (s *Service) DeleteConfigurationSetEventDestination(w http.ResponseWriter, r *http.Request) {
	s.updateEventDestinations(w, r, func(set *ConfigurationSet) error {
		return set.RemoveEventDestination(r.PathValue("eventDestinationName"))
	})
}

// GetConfigurationSetEventDestinations handles the
// GetConfigurationSetEventDestinations operation.
func (s *Service) GetConfigurationSetEventDestinations(w http.ResponseWriter, r *http.Request) {
	set, err := s.storage.GetConfigurationSet(r.Context(), r.PathValue("configurationSetName"))
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, GetEventDestinationsResponse{EventDestinations: append([]*EventDestination{}, set.EventDestinations...)})
}

// updateEventDestinations applies change to the set that the path names.
func (s *Service) updateEventDestinations(w http.ResponseWriter, r *http.Request, change func(*ConfigurationSet) error) {
	writeEmpty(w, s.storage.UpdateConfigurationSet(r.Context(), r.PathValue("configurationSetName"), change))
}
