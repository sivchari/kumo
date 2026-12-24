package server

import (
	"bytes"
	"encoding/xml"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// engineFilterName names the filter of a describe call on database engines.
const engineFilterName = "engine"

// resourceNameParam names the parameter holding the ARN of the resource in a
// call on tags.
const resourceNameParam = "ResourceName"

// resolveShared returns the handler for a request that names no service, for an
// action that several services signing with the same name have. unresolved is
// returned when they do not tell which of them holds what.
//
// AWS serves those services, RDS, Neptune and DocumentDB, as one API with one
// namespace of identifiers, so the request goes, in this order: to the service
// holding the resource it names, to the one owning the engine it creates, to all
// of them when it describes a list, and otherwise to the one the signing name is
// called after. An ARN held by several, among them that last one, goes to it.
// The command the AWS CLI v2 puts in the User-Agent does not count, since each
// of "aws rds", "aws neptune" and "aws docdb" reaches the resources of all three
// on AWS.
func (d *QueryProtocolDispatcher) resolveShared(r *http.Request, action string, unresolved *queryResolveError) (queryHandlerEntry, *queryResolveError) {
	signingName := sigV4SigningName(r)
	signers := signingIdentifiers[signingName]

	sharing, ok := d.sharingHandlers(signingName, action)
	if !ok || len(sharing) < 2 {
		return queryHandlerEntry{}, unresolved
	}

	holders := d.holders(r, signers)

	switch {
	case len(holders) > 1 && r.Form.Get(resourceNameParam) != "" && slices.Contains(holders, signingName):
		return d.resolveByService(signingName, action)
	case len(holders) > 1:
		return queryHandlerEntry{}, unresolved
	case len(holders) == 1:
		return d.resolveByService(holders[0], action)
	}

	for _, identifier := range signers {
		if owner := d.owners[identifier]; owner != nil && owner.OwnsEngine(r.FormValue("Engine")) {
			return d.resolveByService(identifier, action)
		}
	}

	// A request for something none of them holds comes here too, and gets the
	// error of the first.
	if strings.HasPrefix(action, "Describe") {
		return queryHandlerEntry{handler: mergeQueryLists(action, sharing, r.Form)}, nil
	}

	return d.resolveByService(signingName, action)
}

// sharingHandlers returns the handlers of action among the services signing
// with signingName, that of the one the name is called after coming first. It
// reports false if one of those having the action cannot tell what it holds.
func (d *QueryProtocolDispatcher) sharingHandlers(signingName, action string) ([]queryHandlerEntry, bool) {
	var sharing []queryHandlerEntry

	for _, identifier := range signingIdentifiers[signingName] {
		entry, ok := d.actionHandlers[identifier][action]

		switch {
		case !ok:
		case d.owners[identifier] == nil:
			return nil, false
		case identifier == signingName:
			sharing = slices.Insert(sharing, 0, entry)
		default:
			sharing = append(sharing, entry)
		}
	}

	return sharing, true
}

// resolveNamedResource returns the handler of another service signing with rds
// than the one r names, when that one, and not the named one, holds the resource
// r gives the ARN of. AWS serves them as one API, so a client of one reaches the
// tags of the resources of all.
func (d *QueryProtocolDispatcher) resolveNamedResource(r *http.Request, svcID, action string) (queryHandlerEntry, bool) {
	signers := signingIdentifiers[queryRDS]
	if r.Form.Get(resourceNameParam) == "" || !slices.Contains(signers, svcID) {
		return queryHandlerEntry{}, false
	}

	holders := d.holders(r, signers)
	if len(holders) != 1 || holders[0] == svcID {
		return queryHandlerEntry{}, false
	}

	entry, err := d.resolveByService(holders[0], action)

	return entry, err == nil
}

// holders returns the identifiers of the services holding a resource r names.
func (d *QueryProtocolDispatcher) holders(r *http.Request, signers []string) []string {
	var holders []string

	for _, identifier := range signers {
		if owner := d.owners[identifier]; owner != nil && owner.HoldsQueryResource(r.Context(), r.Form) {
			holders = append(holders, identifier)
		}
	}

	return holders
}

// queryList is a Query protocol response to a call that describes a list:
// "<{Action}Response><{Action}Result><{List}>" holding one element per item.
type queryList struct {
	XMLName xml.Name
	Xmlns   string `xml:"xmlns,attr"`
	Result  struct {
		XMLName xml.Name
		List    struct {
			XMLName xml.Name
			Items   []queryListItem `xml:",any"`
		} `xml:",any"`
	} `xml:",any"`
	RequestID string `xml:"ResponseMetadata>RequestId"`
}

type queryListItem struct {
	XMLName xml.Name
	Engine  string `xml:"Engine,omitempty"`
	Inner   []byte `xml:",innerxml"`
}

// mergeQueryLists returns a handler that answers a list call with the items of
// every service in entries, kept to the engines the filters in params ask for.
// The first error any of them reports is the answer instead.
func mergeQueryLists(action string, entries []queryHandlerEntry, params url.Values) QueryServiceHandler {
	engines := filteredEngines(params)

	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeQueryError(w, false, "InternalFailure", "Failed to read request body")

			return
		}

		var merged queryList

		var items []queryListItem

		for i, entry := range entries {
			response := &bufferedResponse{header: make(http.Header), status: http.StatusOK}
			req := r.Clone(r.Context())
			req.Body = io.NopCloser(bytes.NewReader(body))
			req.Header.Set("X-Amz-Target", entry.servicePrefix+"."+action)
			entry.handler(response, req)

			if response.status != http.StatusOK {
				response.writeTo(w)

				return
			}

			var list queryList
			if err := xml.Unmarshal(response.Bytes(), &list); err != nil {
				writeQueryError(w, false, "InternalFailure", "Failed to combine the responses")

				return
			}

			if i == 0 {
				merged = list
			}

			for _, item := range list.Result.List.Items {
				if len(engines) == 0 || slices.Contains(engines, item.Engine) {
					// Inner already has the Engine element, and the namespace
					// is the root's.
					item.Engine, item.XMLName.Space = "", ""
					items = append(items, item)
				}
			}
		}

		merged.Result.List.Items = items
		writeQueryList(w, &merged)
	}
}

// filteredEngines returns the values of the "engine" filter of a describe call,
// which the query string spells "Filters.Filter.N.Values.Value.M".
func filteredEngines(params url.Values) []string {
	var engines []string

	for key := range params {
		prefix, isName := strings.CutSuffix(key, ".Name")
		if !isName || !strings.HasPrefix(prefix, "Filters.") || params.Get(key) != engineFilterName {
			continue
		}

		for valueKey := range params {
			if strings.HasPrefix(valueKey, prefix+".Values.") {
				engines = append(engines, params.Get(valueKey))
			}
		}
	}

	return engines
}

// writeQueryList writes list, declaring its namespace once on the root.
func writeQueryList(w http.ResponseWriter, list *queryList) {
	list.Xmlns = list.XMLName.Space
	list.XMLName.Space, list.Result.XMLName.Space, list.Result.List.XMLName.Space = "", "", ""

	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("x-amzn-RequestId", list.RequestID)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(list)
}

// bufferedResponse holds the response of a handler for further processing.
type bufferedResponse struct {
	bytes.Buffer

	header http.Header
	status int
}

// Header returns the response headers.
func (b *bufferedResponse) Header() http.Header { return b.header }

// WriteHeader records the status code.
func (b *bufferedResponse) WriteHeader(status int) { b.status = status }

func (b *bufferedResponse) writeTo(w http.ResponseWriter) {
	maps.Copy(w.Header(), b.header)
	w.WriteHeader(b.status)
	_, _ = w.Write(b.Bytes())
}
