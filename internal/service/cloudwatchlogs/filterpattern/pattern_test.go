package filterpattern_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/sivchari/kumo/internal/service/cloudwatchlogs/filterpattern"
)

// The log events of the examples on the "Filter pattern syntax" page of the
// CloudWatch Logs user guide.
const (
	badRequest   = "[ERROR 400] BAD REQUEST"
	unauthorized = "[ERROR 401] UNAUTHORIZED REQUEST"
	missing      = "[ERROR 419] MISSING ARGUMENTS"
	invalid      = "[ERROR 420] INVALID ARGUMENTS"
	serverError  = "[ERROR 500] INTERNAL SERVER ERROR"
	succeeded    = "[SUCCESS 200] AUTHORIZED REQUEST"

	simpleJSON = `{"eventType":"UpdateTrail","sourceIPAddress":"111.111.111.111",` +
		`"arrayKey":["value","another value"],"objectList":[{"name":"a","id":1},{"name":"b","id":2}],` +
		`"SomeObject":null,"cluster.name":"c"}`
	nestedJSON = `{"user":{"id":1,"email":"John.Stiles@example.com"},` +
		`"users":[{"id":2,"email":"John.Doe@example.com"},{"id":3,"email":"Jane.Doe@example.com"}],` +
		`"actions":["GET","PUT","DELETE"],"coordinates":[[0,1,2],[4,5,6],[7,8,9]]}`

	access = `127.0.0.1 Prod frank [10/Oct/2000:13:25:15 -0700] "GET /index.html HTTP/1.0" 404 1534`

	getResource  = "INFO 09/25/2014 12:00:00 GET /service/resource/67 1200"
	postPart     = "INFO 09/25/2014 12:00:01 POST /service/resource/67/part/111 1310"
	warningEntry = "WARNING 09/25/2014 12:00:02 Invalid user request"
	errorEntry   = "ERROR 09/25/2014 12:00:02 Failed to process request"
)

func TestParse_DocumentedExamples(t *testing.T) {
	t.Parallel()

	requests := []string{badRequest, unauthorized, missing, invalid}
	entries := []string{getResource, postPart, warningEntry, errorEntry}

	tests := []struct {
		pattern string
		events  []string
		want    []string
	}{
		{pattern: "%AUTHORIZED%", events: []string{unauthorized, succeeded, badRequest}, want: []string{unauthorized, succeeded}},
		{pattern: "ERROR", events: requests, want: requests},
		{pattern: "ERROR ARGUMENTS", events: requests, want: []string{missing, invalid}},
		{pattern: "?ERROR ?ARGUMENTS", events: requests, want: requests},
		{
			pattern: "?ERROR ?ARGUMENTS REQUEST",
			events:  []string{"[INFO] REQUEST FAILED", "[WARN] UNAUTHORIZED REQUEST", "[ERROR] 400 BAD REQUEST", missing},
			want:    []string{"[INFO] REQUEST FAILED", "[WARN] UNAUTHORIZED REQUEST", "[ERROR] 400 BAD REQUEST"},
		},
		{pattern: `"INTERNAL SERVER ERROR"`, events: []string{badRequest, serverError}, want: []string{serverError}},
		{pattern: "ERROR -ARGUMENTS", events: requests, want: []string{badRequest, unauthorized}},

		{pattern: `{ $.eventType = "UpdateTrail" }`},
		{pattern: `{ $.sourceIPAddress != 123.123.* }`},
		{pattern: `{ $.arrayKey[0] = "value" }`},
		{pattern: `{ $.eventType = %Trail% }`},
		{pattern: `{ $.arrayKey[*] = %val.{2}% }`},
		{pattern: `{ $.* = %111\.111\.111\.1[0-9]{1,2}% }`},
		{pattern: `{ $.['cluster.name'] = "c" }`},
		{pattern: `{ $.SomeObject IS NULL }`},
		{pattern: `{ $.SomeOtherObject NOT EXISTS }`},

		{pattern: `{ ($.user.id = 1) && ($.users[0].email = "John.Doe@example.com") }`, events: []string{nestedJSON}, want: []string{nestedJSON}},
		{pattern: `{ $.user.email = "John.Stiles@example.com" || $.coordinates[0][1] = "nonmatch" && $.actions[2] = "nonmatch" }`, events: []string{nestedJSON}, want: []string{nestedJSON}},
		{pattern: `{ ($.user.email = "John.Stiles@example.com" || $.coordinates[0][1] = "nonmatch") && $.actions[2] = "nonmatch" }`, events: []string{nestedJSON}},
		{pattern: `{ ($.user.id = 2 && $.users[0].email = "nonmatch") || $.actions[2] = "GET" }`, events: []string{nestedJSON}},

		{pattern: `[ip=%127\.0\.0\.[1-9]%, user, username, timestamp, request =*.html*, status_code = 4*, bytes]`, events: []string{access}, want: []string{access}},
		{pattern: `[..., request =*.html*, status_code = 4*, bytes]`, events: []string{access}, want: []string{access}},
		{pattern: `[ip, user, username, timestamp, request =*.html*, status_code = 404 || status_code = 410, bytes]`, events: []string{access}, want: []string{access}},
		{pattern: `[w1=ERROR, w2]`, events: entries, want: []string{errorEntry}},
		{pattern: `[w1=ERROR || w1=WARNING, w2]`, events: entries, want: []string{warningEntry, errorEntry}},
		{pattern: `[w1!=ERROR && w1!=WARNING, w2]`, events: entries, want: []string{getResource, postPart}},
		{pattern: `[logLevel, date, time, method, url=%/service/resource/[0-9]+$%, response_time]`, events: entries, want: []string{getResource}},
		{pattern: `[logLevel, date, time, method, url=%/service/resource/[0-9]+/part/[0-9]+$%, response_time]`, events: entries, want: []string{postPart}},
	}

	for _, tt := range tests {
		// The simple JSON examples all match the event they are shown with.
		if tt.events == nil {
			tt.events, tt.want = []string{simpleJSON}, []string{simpleJSON}
		}

		t.Run(tt.pattern, func(t *testing.T) {
			t.Parallel()

			checkMatches(t, tt.pattern, tt.events, tt.want)
		})
	}
}

const (
	integerOne   = `{"a":1}`
	decimalOne   = `{"a":1.0}`
	integerTwo   = `{"a":2}`
	quotedField  = `x "y z"`
	booleanTrue  = `{"a":true}`
	arrayOfTwo   = `{"a":[2]}`
	decimalField = "1.0 x"
	integerField = "1 x"
	otherField   = "2 x"
	nullValue    = `{"a":null}`
	arrayOfOne   = `{"a":[1]}`
	arrayOfNull  = `{"a":[null]}`
	twoWords     = "x y"
)

// The cases that the documentation leaves open, as TestMetricFilter of AWS was
// measured to answer them.
func TestParse_MatchingRules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern string
		events  []string
		want    []string
	}{
		{pattern: "", events: []string{"a", ""}, want: []string{"a", ""}},
		// The documentation gives " " as the pattern that matches everything.
		{pattern: `" "`, events: []string{"x", "two words", ""}, want: []string{"x", "two words", ""}},
		{pattern: `x " "`, events: []string{"x", twoWords}, want: []string{twoWords}},
		// A repetition can leave out its minimum.
		{pattern: "%^a{,2}b$%", events: []string{"b", "aab", "aaab", "a{,2}b"}, want: []string{"b", "aab"}},
		{pattern: `%a\{,2}%`, events: []string{"a", "a{,2}"}, want: []string{"a{,2}"}},
		{pattern: "%^[{,2}]$%", events: []string{"0", "2", ","}, want: []string{"2", ","}},
		{pattern: `%^[]{,2}]$%`, events: []string{"0", "]", "2"}, want: []string{"]", "2"}},
		// A negative index names no element.
		{pattern: `{ $.a.-1 = 1 }`, events: []string{arrayOfOne, `{"a":{"-1":1}}`}, want: []string{`{"a":{"-1":1}}`}},
		{pattern: `{ $.a.-1 IS NULL }`, events: []string{arrayOfNull}},
		{pattern: `{ $.a.-1 NOT EXISTS }`, events: []string{arrayOfOne}, want: []string{arrayOfOne}},
		{pattern: "ERR", events: []string{"xERRORS", "err"}, want: []string{"xERRORS"}},
		{pattern: "a-b", events: []string{"a", "a-b", "ab"}, want: []string{"a"}},
		{pattern: "?ERROR -timeout", events: []string{"INFO", "ERROR timeout"}, want: []string{"INFO"}},
		{pattern: `"say \"hi\""`, events: []string{`say "hi"`, "say hi"}, want: []string{`say "hi"`}},
		{pattern: `{ $.a = 1 }`, events: []string{decimalOne, `{"a":"1"}`, `{"a":"01"}`, booleanTrue}, want: []string{decimalOne, `{"a":"1"}`}},
		{pattern: `{ $.a = "1" }`, events: []string{integerOne, decimalOne}, want: []string{integerOne}},
		{pattern: `{ $.a = 9007199254740993 }`, events: []string{`{"a":9007199254740992}`, `{"a":9007199254740993}`}, want: []string{`{"a":9007199254740993}`}},
		{pattern: `{ $.a > 1e-999 }`, events: []string{`{"a":1e-999}`, integerOne, `{"a":"2"}`, `{"a":1e309}`}, want: []string{integerOne}},
		{pattern: `{ $.a != 1 }`, events: []string{integerTwo, `{"a":"x"}`, `{"a":1e309}`, nullValue, arrayOfTwo, `{}`}, want: []string{integerTwo, `{"a":"x"}`}},
		{pattern: `{ $.a[*] != 2 }`, events: []string{`{"a":[1]}`, `{"a":[1,2]}`, `{"a":[]}`, `{}`}, want: []string{`{"a":[1]}`, `{"a":[]}`}},
		{pattern: `{ $.a.* = 2 }`, events: []string{`{"a":{"x":2}}`, arrayOfTwo, integerTwo}, want: []string{`{"a":{"x":2}}`, arrayOfTwo}},
		{pattern: `{ $.a[*].b >= 2 }`, events: []string{`{"a":[{"b":1},{"b":2}]}`, `{"a":[{"b":1}]}`}, want: []string{`{"a":[{"b":1},{"b":2}]}`}},
		{pattern: `{ $.a IS NULL }`, events: []string{nullValue, `{"a":[null,2]}`, `{}`}, want: []string{nullValue, `{"a":[null,2]}`}},
		{pattern: `{ $.a[*] IS NULL }`, events: []string{`{"a":[null]}`, `{"a":[[null]]}`}, want: []string{`{"a":[null]}`}},
		{pattern: `{ $.a is true }`, events: []string{booleanTrue, `{"a":"true"}`, `{"a":[true]}`}, want: []string{booleanTrue}},
		{pattern: `{ $.a IS FALSE }`, events: []string{`{"a":false}`, `{"a":0}`}, want: []string{`{"a":false}`}},
		{pattern: `{ $.b NOT EXISTS }`, events: []string{`{"a":1}`, `[1]`, `{"a":1} x`, "a"}, want: []string{`{"a":1}`}},
		{pattern: "[a, b]", events: []string{quotedField, "x", `x ""`}, want: []string{quotedField, `x ""`}},
		{pattern: `[a, b=%^y\sz$%]`, events: []string{"x y z", quotedField, `x [y z]`, "x y"}, want: []string{"x y z", quotedField, `x [y z]`}},
		{pattern: "[a, ..., z=c]", events: []string{"a c", "a b c", "c"}, want: []string{"a c", "a b c"}},
		{pattern: "[a=1, b]", events: []string{decimalField, otherField}, want: []string{decimalField}},
		{pattern: `[a="1", b]`, events: []string{integerField, decimalField}, want: []string{integerField}},
		{pattern: "[a > 1, b]", events: []string{otherField, integerField, "y x"}, want: []string{otherField}},
	}

	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			t.Parallel()

			checkMatches(t, tt.pattern, tt.events, tt.want)
		})
	}
}

func checkMatches(t *testing.T, pattern string, events, want []string) {
	t.Helper()

	matches, err := filterpattern.Parse(pattern)
	if err != nil {
		t.Fatalf("Parse(%q) failed: %v", pattern, err)
	}

	got := slices.DeleteFunc(slices.Clone(events), func(event string) bool { return !matches(event) })
	if !slices.Equal(got, want) {
		t.Errorf("Parse(%q) matched %q, want %q", pattern, got, want)
	}
}

func TestParse_InvalidPatterns(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"ERR*":         "Invalid character(s) in term '*'",
		"ERROR:":       "Invalid character(s) in term ':'",
		"a/b":          "Invalid character(s) in term '/'",
		`""`:           `Invalid character(s) in term '""'`,
		`"ERROR`:       `Invalid character(s) in term '"ERROR'`,
		`"ERROR"WARN`:  "",
		"ERROR -":      "Invalid character(s) in term '-'",
		"ERROR %WARN%": "Invalid character(s) in term '%'",
		"%abc":         "If a filter pattern starts with '%' it must end with '%'",
		"%%":           "Invalid character(s) in term '%%'",
		"%(ab)+%":      "Invalid character(s) in term '%('",
		"%a++%":        "Failed to compile regular expression.",
		"{ $.a = 1":    "If a filter pattern starts with '{' it must end with '}'",
		"{ $.a == 1 }": "",
		// Found by FuzzParse: this panicked while compiling the wildcard.
		"{ $.a = \"\x86*\" }":     "",
		"{ $.a foo = 500 }":       "",
		"{ $.a foo }":             "",
		"{ $.a = 1 AND $.b = 2 }": "",
		"{ $.a = null }":          "",
		"{ $.a EXISTS }":          "",
		"{ $.a IS NOT NULL }":     "Invalid character(s) in term 'NOT'",
		"{ ($.a = 1 }":            "",
		"{ $ = 2 }":               "Invalid character(s) in term '$ '",
		"{ $['a'] = 2 }":          "Invalid character(s) in term '$['",
		"{ $.a[-1] = 2 }":         "Invalid character(s) in term '[-'",
		`{ $.a = a:b }`:           "Invalid character(s) in term ':'",
		`{ $.a > "0" }`:           `Invalid character(s) in term '"0"'`,
		"{ $.a[*].* = 2 }":        "Your filter pattern has a JSON path selector that exceeds the maximum of 1 wildcard allowed per json selector.",
		"{ $.* = 1 || $.* = 2 || $.* = 3 || $.* = 4 }": "",
		"{ $.a = %1% || $.a = %2% || $.a = %3% }":      "Your input has exceeded the maximum of 2 regular expressions per filter pattern.",
		"[a, b":           "If a filter pattern starts with '[' it must end with ']'",
		"[1a]":            "Invalid character(s) in term '1a'",
		"[a, a]":          "Duplicate field 'a'",
		"[..., b, ...]":   "Duplicate field '...'",
		"[a == 1]":        "",
		"[a b]":           "",
		`[a>"1", b]`:      `Invalid character(s) in term '"1"'`,
		"[a=x || b=y, b]": "Multiple variables used in a single filter. Var1 : a, Var2 : b",
	}

	for pattern, detail := range tests {
		t.Run(pattern, func(t *testing.T) {
			t.Parallel()

			var refused *filterpattern.Error

			if _, err := filterpattern.Parse(pattern); !errors.As(err, &refused) || refused.Detail != detail {
				t.Errorf("Parse(%q) = %v, want the detail %q", pattern, err, detail)
			}
		})
	}
}
