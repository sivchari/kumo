package ssm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

const (
	actionDescribe = "DescribeParameters"
	actionByPath   = "GetParametersByPath"

	nameHost = "/app/db/host"
	namePass = "/app/db/password"
	nameRole = "/app/role"
	nameBare = "bare"
)

// call sends a request to the service and returns the response.
func call(t *testing.T, s *Service, action, body string) *httptest.ResponseRecorder {
	t.Helper()

	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	r.Header.Set("X-Amz-Target", "AmazonSSM."+action)

	w := httptest.NewRecorder()
	s.DispatchAction(w, r)

	return w
}

// mustCall is call for a request that has to succeed.
func mustCall(t *testing.T, s *Service, action, body string) *httptest.ResponseRecorder {
	t.Helper()

	w := call(t, s, action, body)
	if w.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", action, body, w.Code, w.Body)
	}

	return w
}

// filterService returns a service holding parameters that differ in every
// attribute a filter can name.
func filterService(t *testing.T) *Service {
	t.Helper()

	s := New(NewMemoryStorage())

	for _, body := range []string{
		`{"Name":"` + nameHost + `","Value":"v","Type":"String"}`,
		`{"Name":"` + namePass + `","Value":"v","Type":"SecureString"}`,
		`{"Name":"` + nameRole + `","Value":"v","Type":"SecureString","KeyId":"alias/app","Tier":"Advanced"}`,
		`{"Name":"` + nameBare + `","Value":"v","Type":"StringList","DataType":"aws:ec2:image"}`,
	} {
		mustCall(t, s, "PutParameter", body)
	}

	mustCall(t, s, "AddTagsToResource",
		`{"ResourceType":"Parameter","ResourceId":"`+nameRole+`","Tags":[{"Key":"team","Value":"platform"}]}`)

	return s
}

// names returns the parameter names of a listing.
func names(t *testing.T, w *httptest.ResponseRecorder) []string {
	t.Helper()

	var resp struct {
		Parameters []struct{ Name string }
	}

	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response %q: %v", w.Body, err)
	}

	got := make([]string, 0, len(resp.Parameters))
	for _, p := range resp.Parameters {
		got = append(got, p.Name)
	}

	return got
}

func TestDescribeParameters_Filters(t *testing.T) {
	t.Parallel()

	s := filterService(t)

	tests := []struct {
		name    string
		filters string
		want    []string
	}{
		{"name equals by default", `{"Key":"Name","Values":["bare"]}`, []string{nameBare}},
		{"name begins with", `{"Key":"Name","Option":"BeginsWith","Values":["/app/db/"]}`, []string{nameHost, namePass}},
		{"name contains", `{"Key":"Name","Option":"Contains","Values":["role","host"]}`, []string{nameHost, nameRole}},
		{"type", `{"Key":"Type","Values":["SecureString"]}`, []string{namePass, nameRole}},
		{"type begins with", `{"Key":"Type","Option":"BeginsWith","Values":["String"]}`, []string{nameHost, nameBare}},
		{"the default key", `{"Key":"KeyId","Values":["alias/aws/ssm"]}`, []string{namePass}},
		{"a named key", `{"Key":"KeyId","Values":["alias/app"]}`, []string{nameRole}},
		{"tier", `{"Key":"Tier","Values":["Advanced"]}`, []string{nameRole}},
		{"data type", `{"Key":"DataType","Values":["aws:ec2:image"]}`, []string{nameBare}},
		{"path, one level by default", `{"Key":"Path","Values":["/app"]}`, []string{nameRole}},
		{"path, recursive", `{"Key":"Path","Option":"Recursive","Values":["/app"]}`, []string{nameHost, namePass, nameRole}},
		{"root path", `{"Key":"Path","Option":"OneLevel","Values":["/"]}`, []string{nameBare}},
		{"tag key", `{"Key":"tag:team"}`, []string{nameRole}},
		{"tag value", `{"Key":"tag:team","Values":["platform"]}`, []string{nameRole}},
		{"tag value prefix", `{"Key":"tag:team","Option":"BeginsWith","Values":["plat"]}`, []string{nameRole}},
		{"another tag value", `{"Key":"tag:team","Values":["web"]}`, []string{}},
		{"every filter applies", `{"Key":"Type","Values":["SecureString"]},{"Key":"Path","Values":["/app/db"]}`, []string{namePass}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := names(t, mustCall(t, s, actionDescribe, `{"ParameterFilters":[`+tt.filters+`]}`))
			if !slices.Equal(got, tt.want) {
				t.Errorf("%s lists %v, want %v", tt.filters, got, tt.want)
			}
		})
	}
}

func TestGetParametersByPath_Filters(t *testing.T) {
	t.Parallel()

	s := filterService(t)

	tests := []struct {
		name    string
		filters string
		want    []string
	}{
		{"type", `{"Key":"Type","Values":["SecureString"]}`, []string{namePass, nameRole}},
		{"key", `{"Key":"KeyId","Option":"Equals","Values":["alias/app"]}`, []string{nameRole}},
		// kumo cannot label a version, so no parameter carries a label.
		{"label", `{"Key":"Label","Values":["current"]}`, []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := `{"Path":"/app","Recursive":true,"ParameterFilters":[` + tt.filters + `]}`
			if got := names(t, mustCall(t, s, actionByPath, body)); !slices.Equal(got, tt.want) {
				t.Errorf("%s lists %v, want %v", tt.filters, got, tt.want)
			}
		})
	}
}

func TestParameterFilters_Refused(t *testing.T) {
	t.Parallel()

	s := filterService(t)

	long := strings.Repeat("v", 1025)
	many := strings.Repeat(`"v",`, 50) + `"v"`

	tests := []struct {
		name, action, filter, code string
	}{
		{"unknown key", actionDescribe, `{"Key":"Owner","Values":["v"]}`, ErrInvalidFilterKey},
		{"empty tag key", actionDescribe, `{"Key":"tag:","Values":["v"]}`, ErrInvalidFilterKey},
		{"label when describing", actionDescribe, `{"Key":"Label","Values":["v"]}`, ErrInvalidFilterKey},
		{"name by path", actionByPath, `{"Key":"Name","Values":["v"]}`, ErrInvalidFilterKey},
		{"path by path", actionByPath, `{"Key":"Path","Values":["/v"]}`, ErrInvalidFilterKey},
		{"tier by path", actionByPath, `{"Key":"Tier","Values":["Standard"]}`, ErrInvalidFilterKey},
		{"data type by path", actionByPath, `{"Key":"DataType","Values":["text"]}`, ErrInvalidFilterKey},
		{"tag by path", actionByPath, `{"Key":"tag:team","Values":["v"]}`, ErrInvalidFilterKey},
		{"contains on type", actionDescribe, `{"Key":"Type","Option":"Contains","Values":["v"]}`, ErrInvalidFilterOption},
		{"equals on path", actionDescribe, `{"Key":"Path","Option":"Equals","Values":["/v"]}`, ErrInvalidFilterOption},
		{"recursive on name", actionDescribe, `{"Key":"Name","Option":"Recursive","Values":["v"]}`, ErrInvalidFilterOption},
		{"label prefix", actionByPath, `{"Key":"Label","Option":"BeginsWith","Values":["v"]}`, ErrInvalidFilterOption},
		{"no items", actionDescribe, `{"Key":"Name","Values":[]}`, ErrInvalidFilterValue},
		{"empty value", actionDescribe, `{"Key":"Name","Values":[""]}`, ErrInvalidFilterValue},
		{"long value", actionByPath, `{"Key":"Type","Values":["` + long + `"]}`, ErrInvalidFilterValue},
		{"too many values", actionDescribe, `{"Key":"Name","Values":[` + many + `]}`, ErrInvalidFilterValue},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			w := call(t, s, tt.action, `{"Path":"/app","ParameterFilters":[`+tt.filter+`]}`)

			var resp ParameterError
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("response %q: %v", w.Body, err)
			}

			if w.Code != http.StatusBadRequest || resp.Type != tt.code {
				t.Errorf("response = %d %s, want 400 %s", w.Code, w.Body, tt.code)
			}
		})
	}
}

// A token of one listing does not continue another, filtered differently.
func TestGetParametersByPath_TokenIsBoundToFilters(t *testing.T) {
	t.Parallel()

	s := filterService(t)

	var page GetParametersByPathResponse

	first := mustCall(t, s, actionByPath,
		`{"Path":"/app","Recursive":true,"MaxResults":1,"ParameterFilters":[{"Key":"Type","Values":["SecureString"]}]}`)
	if err := json.Unmarshal(first.Body.Bytes(), &page); err != nil || page.NextToken == "" {
		t.Fatalf("no second page: %s (%v)", first.Body, err)
	}

	w := call(t, s, actionByPath, `{"Path":"/app","Recursive":true,"MaxResults":1,"NextToken":"`+page.NextToken+`"}`)
	if !strings.Contains(w.Body.String(), ErrInvalidNextToken) {
		t.Errorf("unfiltered listing took the token: %d %s", w.Code, w.Body)
	}
}

// A SecureString overwritten without a KeyId keeps its key. One that was not a
// SecureString before has none to keep.
func TestPutParameter_OverwriteWithoutKeyID(t *testing.T) {
	t.Parallel()

	overwrite := `{"Name":"` + nameRole + `","Value":"w","Overwrite":true`
	tests := map[string]struct {
		writes []string
		want   []string
	}{
		"same type":       {[]string{overwrite + `}`}, []string{nameRole}},
		"type given":      {[]string{overwrite + `,"Type":"SecureString"}`}, []string{nameRole}},
		"type came back":  {[]string{overwrite + `,"Type":"String"}`, overwrite + `,"Type":"SecureString"}`}, nil},
		"another key set": {[]string{overwrite + `,"KeyId":"alias/other"}`}, nil},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := filterService(t)
			for _, body := range tt.writes {
				mustCall(t, s, "PutParameter", body)
			}

			got := names(t, mustCall(t, s, actionDescribe, `{"ParameterFilters":[{"Key":"KeyId","Values":["alias/app"]}]}`))
			if !slices.Equal(got, tt.want) {
				t.Errorf("alias/app lists %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPutParameter_TagsWithOverwrite(t *testing.T) {
	t.Parallel()

	s := filterService(t)

	for _, name := range []string{nameRole, "/not/there"} {
		w := call(t, s, "PutParameter",
			`{"Name":"`+name+`","Value":"v","Overwrite":true,"Tags":[{"Key":"owner","Value":"sre"}]}`)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "tags and overwrite can't be used together") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

// Data directories written before tags went with their parameter still hold
// them.
func TestPutParameter_NewParameterHasNoLeftoverTags(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()
	storage.Tags[tagKey(resourceTypeParameter, "/old")] = []Tag{{Key: "team", Value: "gone"}}
	s := New(storage)

	mustCall(t, s, "PutParameter", `{"Name":"/old","Value":"v"}`)

	w := mustCall(t, s, "ListTagsForResource", `{"ResourceType":"Parameter","ResourceId":"/old"}`)
	if strings.Contains(w.Body.String(), "gone") {
		t.Errorf("ListTagsForResource = %s, want no tags", w.Body)
	}
}

func TestPutParameter_Tags(t *testing.T) {
	t.Parallel()

	s := filterService(t)
	mustCall(t, s, "PutParameter", `{"Name":"/tagged","Value":"v","Tags":[{"Key":"owner","Value":"sre"}]}`)

	got := names(t, mustCall(t, s, actionDescribe, `{"ParameterFilters":[{"Key":"tag:owner","Values":["sre"]}]}`))
	if want := []string{"/tagged"}; !slices.Equal(got, want) {
		t.Errorf("tag:owner lists %v, want %v", got, want)
	}

	w := mustCall(t, s, "ListTagsForResource", `{"ResourceType":"Parameter","ResourceId":"/tagged"}`)
	if !strings.Contains(w.Body.String(), `"owner"`) {
		t.Errorf("ListTagsForResource = %s, want the tag of PutParameter", w.Body)
	}
}

// Tags belong to the parameter: a new one of the same name has none.
func TestDeleteParameter_RemovesTags(t *testing.T) {
	t.Parallel()

	for action, body := range map[string]string{
		"DeleteParameter":  `{"Name":"` + nameRole + `"}`,
		"DeleteParameters": `{"Names":["` + nameRole + `"]}`,
	} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()

			s := filterService(t)
			mustCall(t, s, action, body)
			mustCall(t, s, "PutParameter", `{"Name":"`+nameRole+`","Value":"v"}`)

			if got := names(t, mustCall(t, s, actionDescribe, `{"ParameterFilters":[{"Key":"tag:team"}]}`)); len(got) != 0 {
				t.Errorf("the new parameter has the tags of the deleted one: %v", got)
			}
		})
	}
}
