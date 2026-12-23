package cloudwatch

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
)

const (
	testHistoryAlarm = "history-alarm"
	summaryAlarmToOK = "Alarm updated from ALARM to OK"
	summaryCreated   = `Alarm "history-alarm" created`
	summaryUpdated   = `Alarm "history-alarm" updated`
)

type historyItem struct {
	AlarmName       string
	AlarmType       string
	Timestamp       float64
	HistoryItemType string
	HistorySummary  string
	HistoryData     string
}

type historyPage struct {
	AlarmHistoryItems []historyItem
	NextToken         string
}

func describeHistory(t *testing.T, svc *Service, body string) historyPage {
	t.Helper()

	code, resp := postJSON(t, svc, actionDescribeAlarmHistory, body)
	if code != http.StatusOK {
		t.Fatalf("DescribeAlarmHistory %s: code=%d body=%s", body, code, resp)
	}

	var page historyPage
	if err := json.Unmarshal([]byte(resp), &page); err != nil {
		t.Fatalf("unmarshal: %v body=%s", err, resp)
	}

	return page
}

// describeHistoryCBOR sends times as float seconds, like aws-sdk-go-v2 does.
func describeHistoryCBOR(t *testing.T, svc *Service, input *DescribeAlarmHistoryCBORRequest) DescribeAlarmHistoryCBORResponse {
	t.Helper()

	mode, err := cbor.EncOptions{Time: cbor.TimeUnixMicro, TimeTag: cbor.EncTagRequired}.EncMode()
	if err != nil {
		t.Fatal(err)
	}

	body, err := mode.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/cbor")

	rec := httptest.NewRecorder()
	svc.DispatchCBORAction(rec, req, actionDescribeAlarmHistory)

	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d body=%q", rec.Code, rec.Body.String())
	}

	var resp DescribeAlarmHistoryCBORResponse
	if err := cbor.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	return resp
}

func setAlarmState(t *testing.T, svc *Service, state string) {
	t.Helper()

	code, body := postJSON(t, svc, actionSetAlarmState,
		`{"AlarmName": "`+testHistoryAlarm+`", "StateValue": "`+state+`", "StateReason": "set to `+state+`"}`)
	if code != http.StatusOK {
		t.Fatalf("SetAlarmState %s: code=%d body=%s", state, code, body)
	}
}

// newAlarmWithStateChanges creates the alarm and moves it to ALARM and back
// to OK, recording one ConfigurationUpdate and two StateUpdate items.
func newAlarmWithStateChanges(t *testing.T) *Service {
	t.Helper()

	svc := New(NewMemoryStorage(""))
	putTestAlarm(t, svc, testHistoryAlarm)
	setAlarmState(t, svc, "ALARM")
	setAlarmState(t, svc, "OK")

	return svc
}

func newStateValue(t *testing.T, historyData string) string {
	t.Helper()

	var data struct {
		Version  string `json:"version"`
		NewState struct {
			StateValue string `json:"stateValue"`
		} `json:"newState"`
	}

	if err := json.Unmarshal([]byte(historyData), &data); err != nil {
		t.Fatalf("HistoryData is not JSON: %v (%s)", err, historyData)
	}

	if data.Version != alarmHistoryDataVersion {
		t.Errorf("HistoryData version = %q", data.Version)
	}

	return data.NewState.StateValue
}

func TestDescribeAlarmHistory_StateUpdatesNewestFirst(t *testing.T) {
	svc := newAlarmWithStateChanges(t)

	page := describeHistory(t, svc, `{"AlarmName": "`+testHistoryAlarm+`", "HistoryItemType": "StateUpdate"}`)
	if len(page.AlarmHistoryItems) != 2 {
		t.Fatalf("items = %+v, want 2 state updates", page.AlarmHistoryItems)
	}

	newest, oldest := page.AlarmHistoryItems[0], page.AlarmHistoryItems[1]
	if got := newStateValue(t, newest.HistoryData); got != "OK" {
		t.Errorf("newest newState = %q, want OK", got)
	}

	if got := newStateValue(t, oldest.HistoryData); got != "ALARM" {
		t.Errorf("oldest newState = %q, want ALARM", got)
	}

	if newest.HistorySummary != summaryAlarmToOK || newest.AlarmType != alarmTypeMetricAlarm || newest.Timestamp <= 0 {
		t.Errorf("newest item = %+v", newest)
	}
}

func TestDescribeAlarmHistory_IncludesConfigurationUpdates(t *testing.T) {
	svc := newAlarmWithStateChanges(t)

	page := describeHistory(t, svc, `{"AlarmName": "`+testHistoryAlarm+`", "ScanBy": "TimestampAscending"}`)
	if len(page.AlarmHistoryItems) != 3 {
		t.Fatalf("items = %+v, want 3", page.AlarmHistoryItems)
	}

	created := page.AlarmHistoryItems[0]
	if created.HistoryItemType != historyItemConfigurationUpdate || created.HistorySummary != summaryCreated {
		t.Errorf("first item = %+v, want the creation", created)
	}

	if !strings.Contains(created.HistoryData, `"type":"Create"`) || !strings.Contains(created.HistoryData, `"createdAlarm":{"alarmName":"history-alarm"`) {
		t.Errorf("creation HistoryData = %s", created.HistoryData)
	}

	if got := newStateValue(t, page.AlarmHistoryItems[2].HistoryData); got != "OK" {
		t.Errorf("last item newState = %q, want OK", got)
	}
}

func TestDescribeAlarmHistory_PagesWithMaxRecords(t *testing.T) {
	svc := newAlarmWithStateChanges(t)

	var summaries []string

	nextToken := ""

	for range 5 {
		page := describeHistory(t, svc, `{"MaxRecords": 1, "NextToken": "`+nextToken+`"}`)
		if len(page.AlarmHistoryItems) != 1 {
			t.Fatalf("page = %+v, want 1 item", page)
		}

		summaries = append(summaries, page.AlarmHistoryItems[0].HistorySummary)

		if page.NextToken == "" {
			break
		}

		nextToken = page.NextToken
	}

	want := []string{summaryAlarmToOK, "Alarm updated from INSUFFICIENT_DATA to ALARM", summaryCreated}
	if strings.Join(summaries, "|") != strings.Join(want, "|") {
		t.Errorf("summaries across pages = %q, want %q", summaries, want)
	}
}

func TestDescribeAlarmHistory_NewItemsDoNotShiftPages(t *testing.T) {
	svc := newAlarmWithStateChanges(t)

	first := describeHistory(t, svc, `{"MaxRecords": 1}`)

	setAlarmState(t, svc, "ALARM")

	second := describeHistory(t, svc, `{"MaxRecords": 1, "NextToken": "`+first.NextToken+`"}`)
	if len(second.AlarmHistoryItems) != 1 || second.AlarmHistoryItems[0].HistorySummary != "Alarm updated from INSUFFICIENT_DATA to ALARM" {
		t.Errorf("second page = %+v, want the item after the first page", second.AlarmHistoryItems)
	}
}

func TestDescribeAlarmHistory_PagingContinuesAfterReload(t *testing.T) {
	store := NewMemoryStorage("")
	svc := New(store)
	putTestAlarm(t, svc, testHistoryAlarm)
	setAlarmState(t, svc, "ALARM")

	first := describeHistory(t, svc, `{"MaxRecords": 1, "ScanBy": "TimestampAscending"}`)

	data, err := json.Marshal(store)
	if err != nil {
		t.Fatal(err)
	}

	reloaded := NewMemoryStorage("")
	if err := json.Unmarshal(data, reloaded); err != nil {
		t.Fatal(err)
	}

	svc = New(reloaded)
	setAlarmState(t, svc, "OK")

	rest := describeHistory(t, svc, `{"ScanBy": "TimestampAscending", "NextToken": "`+first.NextToken+`"}`)
	if len(rest.AlarmHistoryItems) != 2 || rest.AlarmHistoryItems[1].HistorySummary != summaryAlarmToOK {
		t.Errorf("items after reload = %+v, want the two state updates", rest.AlarmHistoryItems)
	}
}

func TestDescribeAlarmHistory_ReturnedTimestampMatchesItsItem(t *testing.T) {
	svc := New(NewMemoryStorage(""))

	for i := range 20 {
		name := "alarm-" + strconv.Itoa(i)
		putTestAlarm(t, svc, name)

		page := describeHistory(t, svc, `{"AlarmName": "`+name+`"}`)
		timestamp := strconv.FormatFloat(page.AlarmHistoryItems[0].Timestamp, 'f', 3, 64)

		page = describeHistory(t, svc, `{"AlarmName": "`+name+`", "StartDate": `+timestamp+`, "EndDate": `+timestamp+`}`)
		if len(page.AlarmHistoryItems) != 1 {
			t.Fatalf("no item at its own timestamp %s", timestamp)
		}

		input := &DescribeAlarmHistoryCBORRequest{AlarmName: name}
		// aws-sdk-go-v2 cuts a returned time to whole milliseconds.
		returned := describeHistoryCBOR(t, svc, input).AlarmHistoryItems[0].Timestamp.Truncate(time.Millisecond)
		input.StartDate, input.EndDate = returned, returned

		if items := describeHistoryCBOR(t, svc, input).AlarmHistoryItems; len(items) != 1 {
			t.Fatalf("CBOR: no item at its own timestamp %s", returned)
		}

		time.Sleep(time.Millisecond)
	}
}

func TestDescribeAlarmHistory_FiltersByDateRange(t *testing.T) {
	svc := newAlarmWithStateChanges(t)
	hourAgo := time.Now().Add(-time.Hour).Unix()
	inAnHour := time.Now().Add(time.Hour).Unix()

	tests := []struct {
		name string
		body string
		want int
	}{
		{name: "window around now", body: `{"StartDate": ` + strconv.FormatInt(hourAgo, 10) + `, "EndDate": ` + strconv.FormatInt(inAnHour, 10) + `}`, want: 3},
		{name: "starts in the future", body: `{"StartDate": ` + strconv.FormatInt(inAnHour, 10) + `}`, want: 0},
		{name: "ends in the past", body: `{"EndDate": ` + strconv.FormatInt(hourAgo, 10) + `}`, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := len(describeHistory(t, svc, tt.body).AlarmHistoryItems); got != tt.want {
				t.Errorf("items = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestDescribeAlarmHistory_SameStateRecordsNothing(t *testing.T) {
	svc := New(NewMemoryStorage(""))
	putTestAlarm(t, svc, testHistoryAlarm)
	setAlarmState(t, svc, "ALARM")
	setAlarmState(t, svc, "ALARM")

	page := describeHistory(t, svc, `{"AlarmName": "`+testHistoryAlarm+`", "HistoryItemType": "StateUpdate"}`)
	if len(page.AlarmHistoryItems) != 1 {
		t.Errorf("items = %+v, want one state update", page.AlarmHistoryItems)
	}
}

func TestDescribeAlarmHistory_UpdateKeepsStateAndIsRecorded(t *testing.T) {
	svc := New(NewMemoryStorage(""))
	putTestAlarm(t, svc, testHistoryAlarm)
	setAlarmState(t, svc, "ALARM")
	putTestAlarm(t, svc, testHistoryAlarm)

	code, body := postJSON(t, svc, actionDescribeAlarms, `{"AlarmNames": ["`+testHistoryAlarm+`"]}`)
	if code != http.StatusOK || !strings.Contains(body, `"StateValue":"ALARM"`) {
		t.Errorf("DescribeAlarms after update: code=%d body=%s, want the ALARM state kept", code, body)
	}

	page := describeHistory(t, svc, `{"HistoryItemType": "ConfigurationUpdate"}`)
	if len(page.AlarmHistoryItems) != 2 || page.AlarmHistoryItems[0].HistorySummary != summaryUpdated ||
		!strings.Contains(page.AlarmHistoryItems[0].HistoryData, `"type":"Update","updatedAlarm":`) {
		t.Errorf("configuration updates = %+v, want the update first", page.AlarmHistoryItems)
	}
}

func deleteHistoryAlarm(t *testing.T, svc *Service) {
	t.Helper()

	code, body := postJSON(t, svc, actionDeleteAlarms, `{"AlarmNames": ["`+testHistoryAlarm+`"]}`)
	if code != http.StatusOK {
		t.Fatalf("DeleteAlarms: code=%d body=%s", code, body)
	}
}

func TestDescribeAlarmHistory_DeleteKeepsHistory(t *testing.T) {
	svc := newAlarmWithStateChanges(t)
	deleteHistoryAlarm(t, svc)

	for _, body := range []string{`{}`, `{"AlarmName": "` + testHistoryAlarm + `"}`} {
		if items := describeHistory(t, svc, body).AlarmHistoryItems; len(items) != 3 {
			t.Errorf("%s: items after delete = %+v, want the 3 recorded", body, items)
		}
	}
}

func TestDescribeAlarmHistory_DropsItemsPastRetention(t *testing.T) {
	store := NewMemoryStorage("")
	svc := New(store)
	putTestAlarm(t, svc, testHistoryAlarm)
	setAlarmState(t, svc, "ALARM")
	setAlarmState(t, svc, "OK")
	deleteHistoryAlarm(t, svc)

	items := store.AlarmHistory[testHistoryAlarm]
	items[0].Timestamp = time.Now().Add(-alarmHistoryRetention - time.Minute)
	items[1].Timestamp = time.Now().Add(-alarmHistoryRetention + time.Minute)

	if got := describeHistory(t, svc, `{}`).AlarmHistoryItems; len(got) != 2 {
		t.Errorf("items = %+v, want the expired one hidden", got)
	}

	putTestAlarm(t, svc, "other-alarm")

	if got := store.AlarmHistory[testHistoryAlarm]; len(got) != 2 {
		t.Errorf("stored items = %+v, want the expired one dropped", got)
	}

	for i := range store.AlarmHistory[testHistoryAlarm] {
		store.AlarmHistory[testHistoryAlarm][i].Timestamp = time.Now().Add(-alarmHistoryRetention - time.Minute)
	}

	putTestAlarm(t, svc, "other-alarm")

	if got, ok := store.AlarmHistory[testHistoryAlarm]; ok {
		t.Errorf("stored items = %+v, want no entry once all have expired", got)
	}
}

func TestDescribeAlarmHistory_UnknownAlarmIsEmpty(t *testing.T) {
	svc := New(NewMemoryStorage(""))

	code, body := postJSON(t, svc, actionDescribeAlarmHistory, `{"AlarmName": "missing"}`)
	if code != http.StatusOK || body != "{\"AlarmHistoryItems\":[]}\n" {
		t.Errorf("code=%d body=%q, want an empty list", code, body)
	}
}

func TestDescribeAlarmHistory_ContributorMatchesNothing(t *testing.T) {
	svc := newAlarmWithStateChanges(t)
	params := `{"AlarmName": "` + testHistoryAlarm + `", "AlarmContributorId": "deadbeef"}`

	if items := describeHistory(t, svc, params).AlarmHistoryItems; len(items) != 0 {
		t.Errorf("JSON items = %+v, want none", items)
	}

	if body := postQuery(t, svc, actionDescribeAlarmHistory, params).Body.String(); strings.Contains(body, "<member>") {
		t.Errorf("Query body = %s, want no items", body)
	}

	input := &DescribeAlarmHistoryCBORRequest{AlarmName: testHistoryAlarm, AlarmContributorID: "deadbeef"}
	if items := describeHistoryCBOR(t, svc, input).AlarmHistoryItems; len(items) != 0 {
		t.Errorf("CBOR items = %+v, want none", items)
	}
}

func TestDescribeAlarmHistory_RejectsInvalidParameters(t *testing.T) {
	svc := New(NewMemoryStorage(""))

	for _, body := range []string{`{"MaxRecords": 0}`, `{"MaxRecords": 101}`, `{"NextToken": "bogus"}`, `{"NextToken": "0"}`,
		`{"ScanBy": "bogus"}`, `{"HistoryItemType": "bogus"}`, `{"AlarmTypes": ["bogus"]}`} {
		if code, resp := postJSON(t, svc, actionDescribeAlarmHistory, body); code != http.StatusBadRequest {
			t.Errorf("%s: code=%d body=%s, want 400", body, code, resp)
		}
	}
}

func TestQueryProtocol_DescribeAlarmHistoryReturnsXML(t *testing.T) {
	svc := newAlarmWithStateChanges(t)

	rec := postQuery(t, svc, actionDescribeAlarmHistory, `{"AlarmName": "`+testHistoryAlarm+`", "HistoryItemType": "StateUpdate"}`)

	var resp struct {
		Items []struct {
			Timestamp   string `xml:"Timestamp"`
			HistoryData string `xml:"HistoryData"`
		} `xml:"DescribeAlarmHistoryResult>AlarmHistoryItems>member"`
	}

	if err := xml.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v body=%s", err, rec.Body.String())
	}

	if len(resp.Items) != 2 {
		t.Fatalf("items = %+v, want 2", resp.Items)
	}

	if _, err := time.Parse(time.RFC3339, resp.Items[0].Timestamp); err != nil {
		t.Errorf("Timestamp %q is not RFC 3339: %v", resp.Items[0].Timestamp, err)
	}

	if !strings.Contains(resp.Items[0].HistoryData, `"newState":{"stateValue":"OK"`) {
		t.Errorf("HistoryData = %s", resp.Items[0].HistoryData)
	}
}

func TestCBORProtocol_DescribeAlarmHistoryRoundTrip(t *testing.T) {
	svc := newAlarmWithStateChanges(t)

	resp := describeHistoryCBOR(t, svc, &DescribeAlarmHistoryCBORRequest{
		AlarmName: testHistoryAlarm, HistoryItemType: historyItemStateUpdate,
	})
	if len(resp.AlarmHistoryItems) != 2 || resp.AlarmHistoryItems[0].Timestamp.IsZero() ||
		resp.AlarmHistoryItems[0].HistorySummary != summaryAlarmToOK {
		t.Errorf("items = %+v", resp.AlarmHistoryItems)
	}
}

func TestNewAlarmHistoryConfig_EmptyActionsAreArrays(t *testing.T) {
	data, err := json.Marshal(newAlarmHistoryConfig(&Alarm{AlarmName: "no-actions"}))
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{`"alarmActions":[]`, `"okactions":[]`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("config lacks %s: %s", want, data)
		}
	}
}
