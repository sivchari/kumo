package cloudwatch

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
)

const testHistoryAlarm = "history-alarm"

type historyItem struct {
	Timestamp      float64
	HistorySummary string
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

func TestDescribeAlarmHistory_DropsItemsPastRetention(t *testing.T) {
	store := NewMemoryStorage("")
	svc := New(store)
	putTestAlarm(t, svc, testHistoryAlarm)
	setAlarmState(t, svc, "ALARM")
	setAlarmState(t, svc, "OK")

	code, body := postJSON(t, svc, actionDeleteAlarms, `{"AlarmNames": ["`+testHistoryAlarm+`"]}`)
	if code != http.StatusOK {
		t.Fatalf("DeleteAlarms: code=%d body=%s", code, body)
	}

	items := store.AlarmHistory[testHistoryAlarm]
	items[0].Timestamp = time.Now().Add(-alarmHistoryRetention - time.Minute)
	items[1].Timestamp = time.Now().Add(-alarmHistoryRetention + time.Minute)

	// The other items are the two state changes and the deletion.
	if got := describeHistory(t, svc, `{}`).AlarmHistoryItems; len(got) != 3 {
		t.Errorf("items = %+v, want the expired one hidden", got)
	}

	putTestAlarm(t, svc, "other-alarm")

	if got := store.AlarmHistory[testHistoryAlarm]; len(got) != 3 {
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
