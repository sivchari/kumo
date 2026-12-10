package sqs

import (
	"maps"
	"slices"
	"testing"
)

const (
	testSentTimestamp   = "SentTimestamp"
	testReceiveCount    = "ApproximateReceiveCount"
	testAWSTraceHeader  = "AWSTraceHeader"
	testAttrBarOne      = "bar.one"
	testAttrBarTwo      = "bar.two"
	testAttrBarPrefix   = "bar.*"
	testAttrBarExact    = "bar"
	testAttrBarn        = "barn"
	testAttrLowerFoo    = "foo"
	testAttrUpperFoo    = "Foo"
	testStringDataType  = "String"
	testKeptAttribute   = "keep"
	testDroppedAttrName = "drop"
)

func testStringAttr(v string) MessageAttributeValue {
	return MessageAttributeValue{DataType: testStringDataType, StringValue: v}
}

func TestAttributeFilter_MessageAttributes(t *testing.T) {
	t.Parallel()

	attrs := map[string]MessageAttributeValue{
		testAttrLowerFoo: testStringAttr("1"),
		testAttrUpperFoo: testStringAttr("2"),
		testAttrBarOne:   testStringAttr("3"),
		testAttrBarTwo:   testStringAttr("4"),
		testAttrBarExact: testStringAttr("5"),
		testAttrBarn:     testStringAttr("6"),
	}

	every := []string{testAttrUpperFoo, testAttrBarExact, testAttrBarOne, testAttrBarTwo, testAttrBarn, testAttrLowerFoo}

	tests := []struct {
		name  string
		names []string
		want  []string
	}{
		{name: "none requested", names: nil, want: nil},
		{name: "exact is case sensitive", names: []string{testAttrLowerFoo}, want: []string{testAttrLowerFoo}},
		{name: "unknown name", names: []string{"missing"}, want: nil},
		{name: "all keyword", names: []string{attributeNameAll}, want: every},
		{name: "dot star", names: []string{messageAttributeMatchAll}, want: every},
		{name: "prefix", names: []string{testAttrBarPrefix}, want: []string{testAttrBarOne, testAttrBarTwo}},
		{name: "prefix and exact", names: []string{testAttrBarPrefix, testAttrLowerFoo}, want: []string{testAttrBarOne, testAttrBarTwo, testAttrLowerFoo}},
		{name: "all is case sensitive", names: []string{"all"}, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newAttributeFilter(&ReceiveMessageRequest{MessageAttributeNames: tt.names})

			got := slices.Sorted(maps.Keys(f.messageAttributes(attrs)))
			if !slices.Equal(got, tt.want) && (len(got) != 0 || len(tt.want) != 0) {
				t.Errorf("messageAttributes() keys = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAttributeFilter_SystemAttributes(t *testing.T) {
	t.Parallel()

	attrs := map[string]string{
		testSentTimestamp:  "1",
		testReceiveCount:   "2",
		testAWSTraceHeader: "Root=1-abc",
	}

	every := []string{testAWSTraceHeader, testReceiveCount, testSentTimestamp}

	tests := []struct {
		name string
		req  ReceiveMessageRequest
		want []string
	}{
		{name: "none requested", req: ReceiveMessageRequest{}, want: nil},
		{name: "specific", req: ReceiveMessageRequest{MessageSystemAttributeNames: []string{testSentTimestamp}}, want: []string{testSentTimestamp}},
		{name: "deprecated AttributeNames", req: ReceiveMessageRequest{AttributeNames: []string{testReceiveCount}}, want: []string{testReceiveCount}},
		{name: "union of both fields", req: ReceiveMessageRequest{AttributeNames: []string{testSentTimestamp}, MessageSystemAttributeNames: []string{testAWSTraceHeader}}, want: []string{testAWSTraceHeader, testSentTimestamp}},
		{name: "all keyword", req: ReceiveMessageRequest{MessageSystemAttributeNames: []string{attributeNameAll}}, want: every},
		{name: "All in deprecated field", req: ReceiveMessageRequest{AttributeNames: []string{attributeNameAll}}, want: every},
		{name: "valid but absent name", req: ReceiveMessageRequest{MessageSystemAttributeNames: []string{"SenderId"}}, want: nil},
		{name: "unknown name", req: ReceiveMessageRequest{MessageSystemAttributeNames: []string{"Bogus"}}, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newAttributeFilter(&tt.req)

			got := slices.Sorted(maps.Keys(f.systemAttributes(attrs)))
			if !slices.Equal(got, tt.want) && (len(got) != 0 || len(tt.want) != 0) {
				t.Errorf("systemAttributes() keys = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestConvertMessagesToResponse_MD5CoversReturnedAttributesOnly(t *testing.T) {
	t.Parallel()

	msg := &Message{
		MessageID: "id",
		MessageAttributes: map[string]MessageAttributeValue{
			testKeptAttribute:   testStringAttr("a"),
			testDroppedAttrName: testStringAttr("b"),
		},
	}

	got := convertMessagesToResponse([]*Message{msg}, newAttributeFilter(&ReceiveMessageRequest{MessageAttributeNames: []string{testKeptAttribute}}))[0]

	want := md5OfMessageAttributes(map[string]MessageAttributeValue{testKeptAttribute: msg.MessageAttributes[testKeptAttribute]})
	if got.MD5OfMessageAttributes != want {
		t.Errorf("MD5OfMessageAttributes = %q, want the digest of the returned subset %q", got.MD5OfMessageAttributes, want)
	}

	none := convertMessagesToResponse([]*Message{msg}, newAttributeFilter(&ReceiveMessageRequest{}))[0]
	if none.MD5OfMessageAttributes != "" || none.MessageAttributes != nil {
		t.Errorf("no names requested: MD5 = %q, attributes = %v, want both empty", none.MD5OfMessageAttributes, none.MessageAttributes)
	}

	if len(msg.MessageAttributes) != 2 {
		t.Errorf("filtering mutated the stored message attributes: %v", msg.MessageAttributes)
	}
}
