package autoscaling

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const xmlNamespace = "http://autoscaling.amazonaws.com/doc/2011-01-01/"

// tokenPrefix tags the offset a NextToken resumes from.
const tokenPrefix = "autoscaling-offset:"

// operation answers one action.
type operation func(ctx context.Context, r *http.Request) (any, error)

// noResult is the result of an operation whose response has no result element.
type noResult struct{}

// handle adapts a typed handler to an operation.
func handle[T any](fn func(ctx context.Context, req *T) (any, error)) operation {
	return func(ctx context.Context, r *http.Request) (any, error) {
		req := new(T)
		if err := decodeForm(r.Form, req); err != nil {
			return nil, err
		}

		return fn(ctx, req)
	}
}

func (s *Service) operations() map[string]operation {
	ops := map[string]operation{}

	for _, group := range []map[string]operation{
		s.launchConfigurationOperations(),
		s.groupOperations(),
		s.instanceOperations(),
		s.tagOperations(),
		s.policyOperations(),
		s.scheduleOperations(),
		s.lifecycleOperations(),
		s.settingOperations(),
		s.loadBalancingOperations(),
		s.typeOperations(),
		s.refreshOperations(),
	} {
		maps.Copy(ops, group)
	}

	return ops
}

// Actions returns the actions the service implements.
func (s *Service) Actions() []string {
	return slices.Sorted(maps.Keys(s.operations()))
}

// DispatchAction dispatches a Query protocol request.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeError(w, validationError("The request body could not be parsed"))

		return
	}

	action := r.Form.Get("Action")

	op, ok := s.operations()[action]
	if !ok {
		writeError(w, newError(codeInvalidAction, "The action %s is not valid for this endpoint.", action))

		return
	}

	result, err := op(r.Context(), r)
	if err != nil {
		writeError(w, err)

		return
	}

	writeResponse(w, action, result)
}

// responseEnvelope is the body of a successful Query protocol response.
type responseEnvelope struct {
	XMLName   xml.Name
	Xmlns     string        `xml:"xmlns,attr"`
	Result    *namedElement `xml:",omitempty"`
	RequestID string        `xml:"ResponseMetadata>RequestId"`
}

// namedElement encodes a value under a name chosen at run time.
type namedElement struct {
	name  string
	value any
}

// MarshalXML implements xml.Marshaler.
func (n *namedElement) MarshalXML(e *xml.Encoder, _ xml.StartElement) error {
	if err := e.EncodeElement(n.value, xml.StartElement{Name: xml.Name{Local: n.name}}); err != nil {
		return fmt.Errorf("failed to encode %s: %w", n.name, err)
	}

	return nil
}

func writeResponse(w http.ResponseWriter, action string, result any) {
	envelope := &responseEnvelope{
		XMLName:   xml.Name{Local: action + "Response"},
		Xmlns:     xmlNamespace,
		RequestID: uuid.New().String(),
	}
	if _, empty := result.(noResult); !empty {
		envelope.Result = &namedElement{name: action + "Result", value: result}
	}

	writeXML(w, http.StatusOK, envelope)
}

// errorEnvelope is the body of a failed Query protocol response.
type errorEnvelope struct {
	XMLName   xml.Name `xml:"ErrorResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	Type      string   `xml:"Error>Type"`
	Code      string   `xml:"Error>Code"`
	Message   string   `xml:"Error>Message"`
	RequestID string   `xml:"RequestId"`
}

func writeError(w http.ResponseWriter, err error) {
	status, fault := http.StatusBadRequest, "Sender"

	var apiErr *Error
	if !errors.As(err, &apiErr) {
		status, fault = http.StatusInternalServerError, "Receiver"
		apiErr = newError(codeInternal, "%s", err.Error())
	}

	writeXML(w, status, &errorEnvelope{
		Xmlns:     xmlNamespace,
		Type:      fault,
		Code:      apiErr.Code,
		Message:   apiErr.Message,
		RequestID: uuid.New().String(),
	})
}

func writeXML(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "text/xml")
	w.WriteHeader(status)

	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(body)
}

// paginate returns the page of items the request asks for and the token of the
// following one, or "" when items is exhausted.
func paginate[T any](items []T, page Page, defaultSize, maxSize int) ([]T, string, error) {
	size := defaultSize
	if page.MaxRecords != nil {
		size = *page.MaxRecords
	}

	if size < 1 || size > maxSize {
		return nil, "", validationError("MaxRecords must be between 1 and %d", maxSize)
	}

	offset, err := decodeToken(page.NextToken, len(items))
	if err != nil {
		return nil, "", err
	}

	end := min(offset+size, len(items))
	if end == len(items) {
		return items[offset:end], "", nil
	}

	return items[offset:end], base64.RawURLEncoding.EncodeToString([]byte(tokenPrefix + strconv.Itoa(end))), nil
}

// decodeToken parses a NextToken; an empty token starts at the beginning.
func decodeToken(token string, total int) (int, error) {
	if token == "" {
		return 0, nil
	}

	invalid := newError(codeInvalidNextToken, "The NextToken value is not valid.")

	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return 0, invalid
	}

	value, found := strings.CutPrefix(string(raw), tokenPrefix)

	offset, err := strconv.Atoi(value)
	if !found || err != nil || offset < 0 || offset > total {
		return 0, invalid
	}

	return offset, nil
}

// requireNames fails for the first empty member.
func requireNames(pairs ...[2]string) error {
	for _, pair := range pairs {
		if pair[1] == "" {
			return required(pair[0])
		}
	}

	return nil
}

// groupName is the pair requireNames checks a group name with.
func groupName(value string) [2]string {
	return [2]string{memberGroupName, value}
}
