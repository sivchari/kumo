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
		{"name equals by default", `{"Key":"Name","Values":["bare","/app/db"]}`, []string{nameBare}},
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

// Data directories written before tags went with their parameter still hold
// them.
func TestPutParameter_NewParameterHasNoLeftoverTags(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()
	storage.Tags[tagKey(resourceTypeParameter, "/old")] = []Tag{{Key: "team", Value: "gone"}}
	s := New(storage)

	mustCall(t, s, "PutParameter", `{"Name":"/old","Value":"v","Type":"String"}`)

	w := mustCall(t, s, "ListTagsForResource", `{"ResourceType":"Parameter","ResourceId":"/old"}`)
	if strings.Contains(w.Body.String(), "gone") {
		t.Errorf("ListTagsForResource = %s, want no tags", w.Body)
	}
}
