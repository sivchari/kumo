package cligen

import (
	"context"
	_ "embed" // for paginatorsJSON
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
)

// errRepeatedToken ends a paging that would otherwise not end.
var errRepeatedToken = errors.New("cligen: the same next token was received twice")

// paginatorsJSON holds the operations of the CLI that the AWS CLI pages, as
// botocore 1.45.9 lists them in its paginators-1.json files, but by Go names.
// botocore merges the history of DescribeBudgetPerformanceHistory, which is not
// a list, so only the one of the first page is printed; here it is under keep.
//
//go:embed paginators.json
var paginatorsJSON []byte

// pagination names the members of an operation that the AWS CLI pages with.
type pagination struct {
	In      []string `json:"in"`      // the token in the request
	Out     []string `json:"out"`     // the token in the response, when it is not named like In
	Limit   string   `json:"limit"`   // the page size in the request
	Results []string `json:"results"` // the response members merged across the pages
	Keep    []string `json:"keep"`    // the response members taken from the first page
	More    string   `json:"more"`    // the response member that is false on the last page
}

// paginations returns the paginated operations by name, such as
// "dynamodb.Scan".
var paginations = sync.OnceValues(func() (map[string]*pagination, error) {
	var out map[string]*pagination
	if err := json.Unmarshal(paginatorsJSON, &out); err != nil {
		return nil, fmt.Errorf("cligen: paginators.json: %w", err)
	}

	return out, nil
})

// paginationOf returns how to page the operation that takes input, or nil when
// it is not paginated.
func paginationOf(input reflect.Type) (*pagination, error) {
	all, err := paginations()
	if err != nil {
		return nil, err
	}

	return all[strings.TrimSuffix(input.String(), "Input")], nil
}

// Paginate calls an operation the way the AWS CLI does, following every page
// and merging the pages into one response, which holds only the merged members
// and those the AWS CLI takes from the first page.
//
// The operation is called once, and its response returned as it is, when it is
// not paginated, when onePage is set, or when input already has a token or a
// page size. Paginate changes the token members of input.
func Paginate[I, O, F any](ctx context.Context, call func(context.Context, *I, ...func(*F)) (*O, error), input *I, onePage bool) (*O, error) {
	p, err := paginationOf(reflect.TypeFor[I]())
	if err != nil {
		return nil, err
	}

	request := reflect.ValueOf(input).Elem()

	if p == nil || onePage || p.chosenByCaller(request) {
		return call(ctx, input)
	}

	merged := new(O)
	total := reflect.ValueOf(merged).Elem()

	var previous []any

	for first := true; ; first = false {
		out, err := call(ctx, input)
		if err != nil {
			return nil, err
		}

		page := reflect.ValueOf(out).Elem()
		if first {
			p.copyKept(total, page)
		}

		p.addResults(total, page)

		token := p.advance(request, page)
		if token == nil {
			return merged, nil
		}

		if reflect.DeepEqual(token, previous) {
			return nil, errRepeatedToken
		}

		previous = token
	}
}

// chosenByCaller reports whether request has a token or a page size.
func (p *pagination) chosenByCaller(request reflect.Value) bool {
	given := func(name string) bool { return name != "" && !request.FieldByName(name).IsZero() }

	return given(p.Limit) || slices.ContainsFunc(p.In, given)
}

func (p *pagination) copyKept(total, page reflect.Value) {
	for _, path := range p.Keep {
		if from := member(page, path); from.IsValid() && !from.IsZero() {
			allocMember(total, path).Set(from)
		}
	}
}

// addResults appends the lists of page to those of total, and adds its numbers.
func (p *pagination) addResults(total, page reflect.Value) {
	for _, path := range p.Results {
		from := member(page, path)
		if !from.IsValid() || from.IsZero() {
			continue
		}

		switch to := allocMember(total, path); {
		case to.IsZero():
			// An empty list stays a list, not null.
			to.Set(from)
		case to.Kind() == reflect.Slice:
			to.Set(reflect.AppendSlice(to, from))
		default:
			to.SetInt(to.Int() + from.Int())
		}
	}
}

// advance sets the token of request to the one in page and returns it, or
// returns nil when page is the last one.
func (p *pagination) advance(request, page reflect.Value) []any {
	if p.More != "" && isEmpty(member(page, p.More)) {
		return nil
	}

	out := p.Out
	if out == nil {
		out = p.In
	}

	token := make([]any, len(p.In))
	found := false

	for i, name := range p.In {
		to := request.FieldByName(name)

		from := member(page, out[i])
		if isEmpty(from) {
			to.SetZero()

			continue
		}

		to.Set(from)

		token[i] = from.Interface()
		found = true
	}

	if !found {
		return nil
	}

	return token
}

// member returns the field of the struct v at path, such as "A.B" or
// "A.B[-1].C" for the last element of B. It returns the zero Value when a
// pointer or a list on the way is empty.
func member(v reflect.Value, path string) reflect.Value {
	for name := range strings.SplitSeq(path, ".") {
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return reflect.Value{}
			}

			v = v.Elem()
		}

		name, last := strings.CutSuffix(name, "[-1]")
		v = v.FieldByName(name)

		if last {
			if v.Len() == 0 {
				return reflect.Value{}
			}

			v = v.Index(v.Len() - 1)
		}
	}

	return v
}

// allocMember returns the field of the struct v at path, such as "A.B",
// allocating the pointers on the way.
func allocMember(v reflect.Value, path string) reflect.Value {
	for name := range strings.SplitSeq(path, ".") {
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				v.Set(reflect.New(v.Type().Elem()))
			}

			v = v.Elem()
		}

		v = v.FieldByName(name)
	}

	return v
}

// isEmpty reports whether v is missing, or is, or points to, a zero value or an
// empty map.
func isEmpty(v reflect.Value) bool {
	if !v.IsValid() || v.IsZero() {
		return true
	}

	v = reflect.Indirect(v)

	return v.IsZero() || (v.Kind() == reflect.Map && v.Len() == 0)
}
