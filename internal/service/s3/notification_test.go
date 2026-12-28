package s3

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	testTopicArn  = "arn:aws:sns:us-east-1:000000000000:test-topic"
	testLambdaArn = "arn:aws:lambda:us-east-1:000000000000:function:test-fn"

	toQueue       = "queue"
	toTopic       = "topic"
	toLambda      = "lambda"
	toEventBridge = "eventbridge"

	// The ways of creating an object, as event names end.
	opPut       = "Put"
	opCopy      = "Copy"
	opMultipart = "CompleteMultipartUpload"
	opPost      = "Post"
)

// delivery is one event as a destination received it.
type delivery struct {
	destination string
	body        string
}

// destinations records what the service sends to every kind of destination.
type destinations struct{ got chan delivery }

func (d destinations) PublishToSQS(_ context.Context, _, body string) error {
	d.got <- delivery{toQueue, body}

	return nil
}

func (d destinations) Publish(_ context.Context, _, message, _ string) error {
	d.got <- delivery{toTopic, message}

	return nil
}

func (d destinations) InvokeAsync(_ context.Context, _ string, payload []byte) error {
	d.got <- delivery{toLambda, string(payload)}

	return nil
}

func (d destinations) PutEvent(_ context.Context, event *EventBridgeEvent) error {
	d.got <- delivery{toEventBridge, event.Detail}

	return nil
}

// sent waits for the deliveries under way and returns them by destination.
func (d destinations) sent(t *testing.T, svc *Service) []delivery {
	t.Helper()

	if err := svc.Drain(t.Context()); err != nil {
		t.Fatalf("Drain: %v", err)
	}

	var all []delivery
	for len(d.got) > 0 {
		all = append(all, <-d.got)
	}

	slices.SortFunc(all, func(a, b delivery) int { return strings.Compare(a.destination, b.destination) })

	return all
}

func newNotificationTestService(t *testing.T, bucket string) (*MemoryStorage, *Service) {
	t.Helper()

	store := NewMemoryStorage()
	svc := New(store)

	if err := store.CreateBucket(t.Context(), bucket); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	return store, svc
}

// serve calls an object or bucket handler and requires it to succeed.
func serve(t *testing.T, handler http.HandlerFunc, method, bucket, key, query, body string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), method, "/?"+query, strings.NewReader(body))
	req.SetPathValue("bucket", bucket)
	req.SetPathValue("key", key)

	maps.Copy(req.Header, header)

	w := httptest.NewRecorder()
	handler(w, req)

	if w.Code >= http.StatusMultipleChoices {
		t.Fatalf("%s %s/%s: status %d: %s", method, bucket, key, w.Code, w.Body.String())
	}

	return w
}

// createObject creates bucket/key the way the event type names. A copy is of
// bucket/source.
func createObject(t *testing.T, svc *Service, event, bucket, key, content string) {
	t.Helper()

	switch event {
	case opPut:
		serve(t, svc.PutObject, http.MethodPut, bucket, key, "", content, nil)
	case opCopy:
		serve(t, svc.CopyObject, http.MethodPut, bucket, key, "", "", http.Header{"X-Amz-Copy-Source": {bucket + "/source"}})
	case opMultipart:
		upload, err := svc.storage.CreateMultipartUpload(t.Context(), bucket, key, nil)
		if err != nil {
			t.Fatalf("CreateMultipartUpload: %v", err)
		}

		part, err := svc.storage.UploadPart(t.Context(), bucket, key, upload.UploadID, 1, strings.NewReader(content))
		if err != nil {
			t.Fatalf("UploadPart: %v", err)
		}

		serve(t, svc.CompleteMultipartUpload, http.MethodPost, bucket, key, "uploadId="+upload.UploadID,
			`<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>`+part.ETag+`</ETag></Part></CompleteMultipartUpload>`, nil)
	case opPost:
		postObject(t, svc, bucket, key, content)
	}
}

func postObject(t *testing.T, svc *Service, bucket, key, content string) {
	t.Helper()

	var body bytes.Buffer

	form := multipart.NewWriter(&body)

	if err := form.WriteField("key", key); err != nil {
		t.Fatalf("WriteField: %v", err)
	}

	file, err := form.CreateFormFile("file", "upload")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}

	if _, err := io.WriteString(file, content); err != nil {
		t.Fatalf("write file: %v", err)
	}

	if err := form.Close(); err != nil {
		t.Fatalf("close form: %v", err)
	}

	serve(t, svc.PostObject, http.MethodPost, bucket, "", "", body.String(), http.Header{contentTypeHeader: {form.FormDataContentType()}})
}

const eventContent = "event content"

// notificationUploads are new objects and the destination that each is for,
// besides EventBridge, under deliveryConfiguration.
var notificationUploads = []struct {
	event string
	key   string
	want  string
}{
	{opPut, "uploads/my cat.jpg", toQueue},
	{opPut, "uploads/cat.png", ""},
	{opPut, "other/cat.jpg", ""},
	{opCopy, "uploads/copy.jpg", toQueue},
	{opMultipart, "uploads/big.jpg", toQueue},
	{opPost, "uploads/form.jpg", toQueue},
	{opPut, "copies/put", ""},
	{opPut, "topic/put", toTopic},
	{opCopy, "topic/copy", ""},
	{opMultipart, "topic/big", toTopic},
	{opPut, "photos 2026/a+b/put", ""},
	{opCopy, "photos 2026/a+b/copy", toLambda},
	{opCopy, "photos+2026/a%2Bb/not-decoded", ""},
	{opMultipart, "photos 2026/a+b/big", toLambda},
}

func deliveryConfiguration() string {
	return `<NotificationConfiguration>` +
		`<EventBridgeConfiguration></EventBridgeConfiguration>` +
		queueConfigXML("to-queue", []string{eventObjectCreatedAll},
			keyFilterXML(filterRuleXML("prefix", "uploads/"), filterRuleXML("suffix", ".jpg"))) +
		queueConfigXML("to-queue-copies", []string{eventObjectCreatedCopy}, keyFilterXML(filterRuleXML("prefix", "copies/"))) +
		topicConfigXML("to-topic", []string{eventObjectCreatedPut, eventObjectCreatedCMU},
			keyFilterXML(filterRuleXML("prefix", "topic/"))) +
		// "+" stands for a space and "%2B" for a plus in a filter value.
		lambdaConfigXML("to-lambda", []string{eventObjectCreatedCopy, eventObjectCreatedCMU},
			keyFilterXML(filterRuleXML("prefix", "photos+2026/a%2Bb/"))) +
		`</NotificationConfiguration>`
}

// Each destination gets the new objects that its event types and key filter
// select, and EventBridge gets every new object of a bucket that enables it.
func TestEventNotification_Delivery(t *testing.T) {
	t.Parallel()

	const (
		bucket = "notified"
		plain  = "plain"
	)

	store, svc := newNotificationTestService(t, bucket)
	if err := store.CreateBucket(t.Context(), plain); err != nil {
		t.Fatalf("CreateBucket: %v", err)
	}

	got := destinations{got: make(chan delivery, 10)}
	svc.SetSQSPublisher(got)
	svc.SetSNSPublisher(got)
	svc.SetLambdaInvoker(got)
	svc.SetEventBridgePublisher(got)

	// The source of the copies is put before anything is configured.
	createObject(t, svc, opPut, bucket, "source", eventContent)
	got.sent(t, svc)

	configuration := deliveryConfiguration()
	serve(t, svc.PutBucketNotificationConfiguration, http.MethodPut, bucket, "", "notification", configuration, nil)
	assertNotificationConfiguration(t, svc, bucket, configuration)

	for _, upload := range notificationUploads {
		createObject(t, svc, upload.event, bucket, upload.key, eventContent)
		deliveries := got.sent(t, svc)

		obj, err := store.GetObject(t.Context(), bucket, upload.key)
		if err != nil {
			t.Fatalf("GetObject: %v", err)
		}

		assertDelivered(t, deliveries, upload.event, bucket, upload.key, obj.ETag, upload.want)
	}

	createObject(t, svc, opPut, plain, "uploads/cat.jpg", eventContent)

	if deliveries := got.sent(t, svc); len(deliveries) != 0 {
		t.Errorf("a bucket without a configuration delivered %v", deliveries)
	}
}

// assertDelivered requires one delivery to EventBridge and one to the
// destination want, if it is not empty.
func assertDelivered(t *testing.T, deliveries []delivery, event, bucket, key, etag, want string) {
	t.Helper()

	wanted := []string{toEventBridge}
	if want != "" {
		wanted = append(wanted, want)
	}

	got := make([]string, len(deliveries))
	for i, d := range deliveries {
		got[i] = d.destination
	}

	if !slices.Equal(got, wanted) {
		t.Errorf("%s %q delivered to %v, want %v", event, key, got, wanted)

		return
	}

	assertEventBridgeDetail(t, deliveries[0].body, bucket, key)

	if want != "" {
		assertEventRecord(t, deliveries[1], event, bucket, key, etag)
	}
}

// assertNotificationConfiguration requires the bucket's configuration to read
// back as it was put, or Terraform plans the difference on every run.
func assertNotificationConfiguration(t *testing.T, svc *Service, bucket, want string) {
	t.Helper()

	w := serve(t, svc.GetBucketNotificationConfiguration, http.MethodGet, bucket, "", "notification", "", nil)

	var got, sent NotificationConfiguration
	if err := xml.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal the configuration: %v", err)
	}

	if err := xml.Unmarshal([]byte(want), &sent); err != nil {
		t.Fatalf("unmarshal the configuration put: %v", err)
	}

	got.XMLName, got.Xmlns = sent.XMLName, sent.Xmlns

	if !reflect.DeepEqual(got, sent) {
		t.Errorf("configuration read back = %s", w.Body.String())
	}
}

// assertEventRecord requires d to describe the object of the given ETag.
func assertEventRecord(t *testing.T, d delivery, event, bucket, key, etag string) {
	t.Helper()

	var notification EventNotification
	if err := json.Unmarshal([]byte(d.body), &notification); err != nil || len(notification.Records) != 1 {
		t.Fatalf("%s got %q, want one record (err %v)", d.destination, d.body, err)
	}

	record := notification.Records[0]
	object := record.S3.Object

	decoded, err := url.QueryUnescape(object.Key)
	if err != nil || decoded != key {
		t.Errorf("record key = %q, want %q URL encoded", object.Key, key)
	}

	want := EventRecordObject{Key: object.Key, Size: int64(len(eventContent)), ETag: strings.Trim(etag, `"`)}
	if object != want {
		t.Errorf("record object = %+v, want %+v", object, want)
	}

	if name := strings.TrimPrefix(record.EventName, "s3:"); name != "ObjectCreated:"+event {
		t.Errorf("record event = %q, want ObjectCreated:%s", record.EventName, event)
	}

	if b := record.S3.Bucket; b.Name != bucket || b.Arn != "arn:aws:s3:::"+bucket {
		t.Errorf("record bucket = %+v", b)
	}

	if record.S3.ConfigurationID != "to-"+d.destination {
		t.Errorf("record configuration = %q, want to-%s", record.S3.ConfigurationID, d.destination)
	}
}

func assertEventBridgeDetail(t *testing.T, body, bucket, key string) {
	t.Helper()

	var detail struct {
		Bucket struct {
			Name string `json:"name"`
		} `json:"bucket"`
		Object struct {
			Key  string `json:"key"`
			Size int    `json:"size"`
			ETag string `json:"etag"`
		} `json:"object"`
	}

	if err := json.Unmarshal([]byte(body), &detail); err != nil {
		t.Fatalf("EventBridge detail %q: %v", body, err)
	}

	if detail.Bucket.Name != bucket || detail.Object.Key != key || detail.Object.Size != len(eventContent) || detail.Object.ETag == "" {
		t.Errorf("EventBridge detail of %q = %s", key, body)
	}
}
