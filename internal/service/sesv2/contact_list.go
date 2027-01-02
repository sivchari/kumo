package sesv2

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"
)

const msgContactListNotExist = "The contact list does not exist"

// CreateContactList creates the contact list of the account, which has no more
// than one.
func (s *MemoryStorage) CreateContactList(_ context.Context, list *ContactList) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := checkContactList(list); err != nil {
		return err
	}

	if _, exists := s.ContactLists[list.Name]; exists {
		return &IdentityError{Code: errAlreadyExists, Message: "The contact list already exists"}
	}

	if len(s.ContactLists) > 0 {
		return &IdentityError{Code: "LimitExceededException", Message: "An account can have one contact list"}
	}

	created := list.clone()
	created.CreatedTimestamp = time.Now()
	created.LastUpdatedTimestamp = created.CreatedTimestamp
	s.ContactLists[list.Name] = created

	s.saveLocked()

	return nil
}

// GetContactList returns the contact list name.
func (s *MemoryStorage) GetContactList(_ context.Context, name string) (*ContactList, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	list, exists := s.ContactLists[name]
	if !exists {
		return nil, &IdentityError{Code: errNotFound, Message: msgContactListNotExist}
	}

	return list.clone(), nil
}

// ListContactLists returns the contact lists in name order.
func (s *MemoryStorage) ListContactLists(_ context.Context) ([]*ContactList, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	lists := make([]*ContactList, 0, len(s.ContactLists))
	for _, name := range slices.Sorted(maps.Keys(s.ContactLists)) {
		lists = append(lists, s.ContactLists[name].clone())
	}

	return lists, nil
}

// UpdateContactList replaces the description and the topics of a contact list.
func (s *MemoryStorage) UpdateContactList(_ context.Context, list *ContactList) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := checkContactList(list); err != nil {
		return err
	}

	stored, exists := s.ContactLists[list.Name]
	if !exists {
		return &IdentityError{Code: errNotFound, Message: msgContactListNotExist}
	}

	updated := stored.clone()
	updated.Description, updated.Topics = list.Description, slices.Clone(list.Topics)
	updated.LastUpdatedTimestamp = time.Now()
	s.ContactLists[list.Name] = updated

	s.saveLocked()

	return nil
}

// DeleteContactList deletes a contact list.
func (s *MemoryStorage) DeleteContactList(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.ContactLists[name]; !exists {
		return &IdentityError{Code: errNotFound, Message: msgContactListNotExist}
	}

	delete(s.ContactLists, name)

	s.saveLocked()

	return nil
}

func checkContactList(list *ContactList) error {
	if list.Name == "" {
		return &IdentityError{Code: errBadRequest, Message: "ContactListName is required"}
	}

	for _, topic := range list.Topics {
		if topic.TopicName == "" || topic.DisplayName == "" || topic.DefaultSubscriptionStatus == "" {
			return &IdentityError{Code: errBadRequest, Message: "A topic needs TopicName, DisplayName and DefaultSubscriptionStatus"}
		}
	}

	return nil
}

// CreateContactList handles the CreateContactList operation.
func (s *Service) CreateContactList(w http.ResponseWriter, r *http.Request) {
	var req ContactList
	if !readRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.CreateContactList(r.Context(), &req))
}

// GetContactList handles the GetContactList operation.
func (s *Service) GetContactList(w http.ResponseWriter, r *http.Request) {
	list, err := s.storage.GetContactList(r.Context(), r.PathValue("contactListName"))
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, GetContactListResponse{
		ContactListName:      list.Name,
		Description:          list.Description,
		Topics:               list.Topics,
		Tags:                 list.Tags,
		CreatedTimestamp:     epochSeconds(list.CreatedTimestamp),
		LastUpdatedTimestamp: epochSeconds(list.LastUpdatedTimestamp),
	})
}

// ListContactLists handles the ListContactLists operation.
func (s *Service) ListContactLists(w http.ResponseWriter, r *http.Request) {
	lists, err := s.storage.ListContactLists(r.Context())
	if err != nil {
		writeStorageError(w, err)

		return
	}

	response := ListContactListsResponse{ContactLists: []ContactListSummary{}}
	for _, list := range lists {
		response.ContactLists = append(response.ContactLists, ContactListSummary{
			ContactListName:      list.Name,
			LastUpdatedTimestamp: epochSeconds(list.LastUpdatedTimestamp),
		})
	}

	writeJSONResponse(w, response)
}

// UpdateContactList handles the UpdateContactList operation.
func (s *Service) UpdateContactList(w http.ResponseWriter, r *http.Request) {
	var req ContactList
	if !readRequest(w, r, &req) {
		return
	}

	req.Name = r.PathValue("contactListName")
	writeEmpty(w, s.storage.UpdateContactList(r.Context(), &req))
}

// DeleteContactList handles the DeleteContactList operation.
func (s *Service) DeleteContactList(w http.ResponseWriter, r *http.Request) {
	writeEmpty(w, s.storage.DeleteContactList(r.Context(), r.PathValue("contactListName")))
}
