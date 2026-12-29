package server

import (
	"bytes"
	"encoding/xml"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

// engineFilterName names the filter of a describe call on database engines.
const engineFilterName = "engine"

// resourceNameParam names the parameter holding the ARN of the resource in a
// call on tags.
const resourceNameParam = "ResourceName"

// actionDescribeClusterSnapshots is the describe call whose list is paged.
const actionDescribeClusterSnapshots = "DescribeDBClusterSnapshots"

// rdsGroupActions maps the actions on DB subnet groups and DB parameter groups
// to the other services that have them. AWS keeps one set of these groups for
// the three, so RDS, which holds them, answers for the others. DocumentDB has no
// DB parameter groups.
var rdsGroupActions = map[string][]string{
	"CreateDBSubnetGroup":       {queryDocumentDB, queryNeptune},
	"DeleteDBSubnetGroup":       {queryDocumentDB, queryNeptune},
	"DescribeDBSubnetGroups":    {queryDocumentDB, queryNeptune},
	"ModifyDBSubnetGroup":       {queryDocumentDB, queryNeptune},
	"CreateDBParameterGroup":    {queryNeptune},
	"DeleteDBParameterGroup":    {queryNeptune},
	"DescribeDBParameterGroups": {queryNeptune},
	"DescribeDBParameters":      {queryNeptune},
	"ModifyDBParameterGroup":    {queryNeptune},
	"ResetDBParameterGroup":     {queryNeptune},

	"CreateDBClusterParameterGroup":    {queryDocumentDB, queryNeptune},
	"DeleteDBClusterParameterGroup":    {queryDocumentDB, queryNeptune},
	"DescribeDBClusterParameterGroups": {queryDocumentDB, queryNeptune},
	"DescribeDBClusterParameters":      {queryDocumentDB, queryNeptune},
	"ModifyDBClusterParameterGroup":    {queryDocumentDB, queryNeptune},
	"ResetDBClusterParameterGroup":     {queryDocumentDB, queryNeptune},
}

// resolveShared returns the handler for a request that names no service, for an
// action that several services signing with the same name have. unresolved is
// returned when they do not tell which of them holds what.
//
// AWS serves those services, RDS, Neptune and DocumentDB, as one API with one
// namespace of identifiers, so the request goes, in this order: to the service
// holding the resource it names, to the one owning the engine it creates, to all
// of them when it describes a list, and otherwise to the one the signing name is
// called after. A resource held by several goes to the only one holding it as the
// request spells it, and is ambiguous if there is no such one. A list of DB
// cluster snapshots naming none goes to all of them whatever else it names. The
// command the AWS CLI v2 puts in the User-Agent does not count, since each of
// "aws rds", "aws neptune" and "aws docdb" reaches the resources of all three on
// AWS.
func (d *QueryProtocolDispatcher) resolveShared(r *http.Request, action string, unresolved *queryResolveError) (queryHandlerEntry, *queryResolveError) {
	signingName := sigV4SigningName(r)
	signers := signingIdentifiers[signingName]

	sharing, ok := d.sharingHandlers(signingName, action)
	if !ok || len(sharing) < 2 {
		return queryHandlerEntry{}, unresolved
	}

	// Snapshots outlive their cluster, so the service holding a live cluster of
	// the name such a list asks about does not say who has them.
	if action == actionDescribeClusterSnapshots && r.Form.Get(rdsapi.ParamClusterSnapshot) == "" {
		return queryHandlerEntry{handler: mergeQueryLists(action, sharing, r.Form)}, nil
	}

	holders := d.holders(r, signers)

	switch {
	case len(holders) > 1:
		// An error of its own, so that the action does not fall back to the
		// service that had it first: neither a change nor a delete must guess.
		return queryHandlerEntry{}, ambiguousActionError(action)
	case len(holders) == 1:
		return d.resolveByService(holders[0], action)
	}

	if identifier := d.engineOwner(r, signers); identifier != "" {
		return d.resolveByService(identifier, action)
	}

	// A request for something none of them holds comes here too, and gets the
	// error of the first.
	if strings.HasPrefix(action, "Describe") {
		return queryHandlerEntry{handler: mergeQueryLists(action, sharing, r.Form)}, nil
	}

	return d.resolveByService(signingName, action)
}

// engineOwner returns the identifier of the service owning the engine r names,
// or "" if none does.
func (d *QueryProtocolDispatcher) engineOwner(r *http.Request, signers []string) string {
	for _, identifier := range signers {
		if owner := d.owners[identifier]; owner != nil && owner.OwnsEngine(r.FormValue("Engine")) {
			return identifier
		}
	}

	return ""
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

// rdsSharedDescribes are the calls AWS documents to return, through the RDS API,
// the Neptune and DocumentDB resources as well as those of RDS.
var rdsSharedDescribes = map[string]bool{
	"DescribeDBClusters":  true,
	"DescribeDBInstances": true,
}

// resolveRDSDescribe returns the handler of one of rdsSharedDescribes for a
// client of RDS: the one resolveShared chooses for a request naming no service,
// or own if the services sharing the signing name cannot be told apart.
func (d *QueryProtocolDispatcher) resolveRDSDescribe(r *http.Request, action string, own queryHandlerEntry) (queryHandlerEntry, *queryResolveError) {
	unresolved := &queryResolveError{}

	shared, err := d.resolveShared(r, action, unresolved)
	if err == unresolved {
		return own, nil
	}

	return shared, err
}

// resolveNamedResource returns the handler of another service signing with rds
// than the one r names, when r gives the ARN of a resource that only the other
// one holds, or that only the other one holds as the ARN spells it, though the
// named one may hold it in another case. AWS serves them as one API, so a client
// of one reaches the tags of the resources of all.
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
// Of several, it returns only the one holding it as r spells it, if just one
// does.
func (d *QueryProtocolDispatcher) holders(r *http.Request, signers []string) []string {
	var holders, asSpelled []string

	for _, identifier := range signers {
		owner := d.owners[identifier]
		if owner == nil || !owner.HoldsQueryResource(r.Context(), r.Form) {
			continue
		}

		holders = append(holders, identifier)

		if owner.HoldsQueryResourceAsSpelled(r.Context(), r.Form) {
			asSpelled = append(asSpelled, identifier)
		}
	}

	if len(asSpelled) == 1 {
		return asSpelled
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
		Marker  string `xml:"Marker,omitempty"`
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
	// The identifiers of the resource a list item is or belongs to, one of
	// which the list is ordered and paged by.
	SnapshotID string `xml:"DBClusterSnapshotIdentifier,omitempty"`
	InstanceID string `xml:"DBInstanceIdentifier,omitempty"`
	ClusterID  string `xml:"DBClusterIdentifier,omitempty"`
	Inner      []byte `xml:",innerxml"`
}

// pagedLists holds, for every paged describe call, the identifier its items are
// ordered by.
var pagedLists = map[string]func(queryListItem) string{
	actionDescribeClusterSnapshots: func(i queryListItem) string { return i.SnapshotID },
	"DescribeDBInstances":          func(i queryListItem) string { return i.InstanceID },
	"DescribeDBClusters":           func(i queryListItem) string { return i.ClusterID },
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

		var more bool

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

			more = more || list.Result.Marker != ""

			for _, item := range list.Result.List.Items {
				if len(engines) == 0 || slices.Contains(engines, item.Engine) {
					items = append(items, item)
				}
			}
		}

		merged.Result.Marker = ""
		if nameOf, paged := pagedLists[action]; paged {
			items, merged.Result.Marker = pageItems(items, nameOf, params, more)
		}

		merged.Result.List.Items = items
		writeQueryList(w, &merged)
	}
}

// pageItems returns the page of the items of several services that params ask
// for, ordered by nameOf, and the marker of the next one. more reports that a
// service has items beyond the ones it gave.
//
// Each service pages by identifier from the same marker, so the first ones of
// all of them together are the page. A page ends before an identifier that
// continues past it, so that the next one, which starts after its marker, does
// not skip an item another service has under the same name.
func pageItems(items []queryListItem, nameOf func(queryListItem) string, params url.Values, more bool) ([]queryListItem, string) {
	slices.SortStableFunc(items, func(a, b queryListItem) int {
		return strings.Compare(nameOf(a), nameOf(b))
	})

	// The services have already refused a value out of range.
	size, err := strconv.Atoi(params.Get("MaxRecords"))
	if err != nil {
		size = rdsapi.DefaultMaxRecords
	}

	if len(items) > size {
		for size > 0 && nameOf(items[size-1]) == nameOf(items[size]) {
			size--
		}

		items, more = items[:size], true
	}

	if !more || len(items) == 0 {
		return items, ""
	}

	return items, rdsapi.PageMarker(nameOf(items[len(items)-1]))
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

	for i := range list.Result.List.Items {
		// Inner already has these elements, and the namespace is the root's.
		item := &list.Result.List.Items[i]
		item.Engine, item.SnapshotID, item.InstanceID, item.ClusterID, item.XMLName.Space = "", "", "", "", ""
	}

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
