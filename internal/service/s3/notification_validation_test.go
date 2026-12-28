package s3

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testQueueArn = "arn:aws:sqs:us-east-1:000000000000:test-queue"

func filterRuleXML(name, value string) string {
	return fmt.Sprintf(`<FilterRule><Name>%s</Name><Value>%s</Value></FilterRule>`, name, value)
}

// keyFilterXML wraps FilterRule elements in a Filter/S3Key element.
func keyFilterXML(rules ...string) string {
	return `<Filter><S3Key>` + strings.Join(rules, "") + `</S3Key></Filter>`
}

func configXML(element, destination, arn, id string, events []string, filter string) string {
	body := `<` + element + `><Id>` + id + `</Id><` + destination + `>` + arn + `</` + destination + `>`
	for _, e := range events {
		body += `<Event>` + e + `</Event>`
	}

	return body + filter + `</` + element + `>`
}

func queueConfigXML(id string, events []string, filter string) string {
	return configXML("QueueConfiguration", "Queue", testQueueArn, id, events, filter)
}

func topicConfigXML(id string, events []string, filter string) string {
	return configXML("TopicConfiguration", "Topic", testTopicArn, id, events, filter)
}

func lambdaConfigXML(id string, events []string, filter string) string {
	return configXML("CloudFunctionConfiguration", "CloudFunction", testLambdaArn, id, events, filter)
}

type overlapCase struct {
	configs []string
	refused bool
}

func overlapCases() map[string]overlapCase {
	put := []string{eventObjectCreatedPut}
	images := keyFilterXML(filterRuleXML("prefix", "images"))
	bySuffix := func(suffix string) string { return keyFilterXML(filterRuleXML("suffix", suffix)) }
	imagesBySuffix := func(suffix string) string {
		return keyFilterXML(filterRuleXML("prefix", "images"), filterRuleXML("suffix", suffix))
	}

	return map[string]overlapCase{
		"no filter and a prefix": {
			configs: []string{topicConfigXML("a", put, ""), topicConfigXML("b", put, images)},
			refused: true,
		},
		"nested suffixes of intersecting events": {
			configs: []string{
				topicConfigXML("a", []string{eventObjectCreatedAll}, bySuffix("jpg")),
				topicConfigXML("b", put, bySuffix("pg")),
			},
			refused: true,
		},
		"nested prefixes of a queue and a function": {
			configs: []string{
				queueConfigXML("a", put, images),
				lambdaConfigXML("b", put, keyFilterXML(filterRuleXML("prefix", "images/"))),
			},
			refused: true,
		},
		"two prefix rules in one filter": {
			configs: []string{topicConfigXML("a", put, keyFilterXML(filterRuleXML("prefix", "a/"), filterRuleXML("prefix", "b/")))},
			refused: true,
		},
		"one prefix with separate suffixes": {
			configs: []string{
				topicConfigXML("a", put, imagesBySuffix(".jpg")),
				topicConfigXML("b", put, imagesBySuffix(".png")),
			},
		},
		"one filter for separate events": {
			configs: []string{topicConfigXML("a", put, images), topicConfigXML("b", []string{"s3:ObjectRemoved:*"}, images)},
		},
	}
}

// AWS refuses a configuration in which one object event could match two
// destinations:
// https://docs.aws.amazon.com/AmazonS3/latest/userguide/notification-how-to-filtering.html
func TestPutBucketNotificationConfiguration_Overlap(t *testing.T) {
	t.Parallel()

	for name, tc := range overlapCases() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, svc := newNotificationTestService(t, "overlap")
			body := `<NotificationConfiguration>` + strings.Join(tc.configs, "") + `</NotificationConfiguration>`
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/?notification", strings.NewReader(body))
			req.SetPathValue("bucket", "overlap")

			w := httptest.NewRecorder()
			svc.PutBucketNotificationConfiguration(w, req)

			if !tc.refused {
				if w.Code != http.StatusOK {
					t.Errorf("status = %d, want 200: %s", w.Code, w.Body.String())
				}

				return
			}

			var got ErrorResponse
			if err := xml.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusBadRequest || got.Code != "InvalidArgument" {
				t.Errorf("response = %d %s, want 400 InvalidArgument", w.Code, w.Body.String())
			}
		})
	}
}
