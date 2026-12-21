package sqs

import (
	"strconv"
	"strings"
	"testing"
)

const (
	standardTargetARN = "arn:aws:sqs:us-east-1:000000000000:document-dlq"
	fifoTargetARN     = "arn:aws:sqs:us-east-1:000000000000:document-dlq.fifo"
	otherRegionARN    = "arn:aws:sqs:eu-west-1:000000000000:document-dlq"
	otherAccountARN   = "arn:aws:sqs:us-east-1:210987654321:document-dlq"
)

func redriveDocument(target string, count int) string {
	return redriveDocumentText(target, strconv.Itoa(count))
}

// redriveDocumentText is a redrive policy whose count is the JSON text given.
func redriveDocumentText(target, count string) string {
	return `{"deadLetterTargetArn":"` + target + `","maxReceiveCount":` + count + `}`
}

func redriveMessage(policy, reason string) string {
	return "Value " + policy + " for parameter RedrivePolicy is invalid. Reason: " + reason
}

func maxReceiveCountMessage(supplied string) string {
	return "Invalid value for maxReceiveCount: " + supplied + ", valid values are from 1 to 1000 both inclusive."
}

// redriveFixture is a store holding one standard and one FIFO dead letter queue.
func redriveFixture(t *testing.T) *MemoryStorage {
	t.Helper()

	s := NewMemoryStorage(testBaseURL)
	mustCreateQueue(t, s, "document-dlq", nil)
	mustCreateQueue(t, s, "document-dlq.fifo", map[string]string{queueAttrFifoQueue: attrValueTrue})

	return s
}

type redriveCase struct {
	name   string
	fifo   bool
	policy string
	// code and message describe the refusal; an empty message accepts the policy.
	code, message string
}

func redriveCases() []redriveCase {
	noTarget := `{"maxReceiveCount":1}`
	noCount := `{"deadLetterTargetArn":"` + standardTargetARN + `"}`
	blankTarget := `{"deadLetterTargetArn":"","maxReceiveCount":1}`
	spaceTarget := `{"deadLetterTargetArn":"   ","maxReceiveCount":1}`
	ghost := redriveDocument("arn:aws:sqs:us-east-1:000000000000:never-created", 1)
	notARN := redriveDocument("never-created", 1)
	mismatchedToFifo := redriveDocument(fifoTargetARN, 1)
	mismatchedToStandard := redriveDocument(standardTargetARN, 1)

	return []redriveCase{
		{name: "lowest count", policy: redriveDocument(standardTargetARN, 1)},
		{name: "highest count", policy: redriveDocument(standardTargetARN, 1000)},
		{name: "count as a string of digits", policy: redriveDocumentText(standardTargetARN, `"500"`)},
		{name: "FIFO source to FIFO target", fifo: true, policy: redriveDocument(fifoTargetARN, 5)},
		{name: "count below the range", policy: redriveDocument(standardTargetARN, 0), code: errCodeInvalidParameterValue, message: redriveMessage(redriveDocument(standardTargetARN, 0), maxReceiveCountMessage("0"))},
		{name: "count past the range", policy: redriveDocument(standardTargetARN, 1001), code: errCodeInvalidParameterValue, message: redriveMessage(redriveDocument(standardTargetARN, 1001), maxReceiveCountMessage("1001"))},
		{name: "negative count", policy: redriveDocument(standardTargetARN, -1), code: errCodeInvalidParameterValue, message: redriveMessage(redriveDocument(standardTargetARN, -1), maxReceiveCountMessage("-1"))},
		{name: "count that is no number", policy: redriveDocumentText(standardTargetARN, `"many"`), code: errCodeInvalidParameterValue, message: redriveMessage(redriveDocumentText(standardTargetARN, `"many"`), maxReceiveCountMessage("many"))},
		{name: "no maxReceiveCount", policy: noCount, code: errCodeInvalidParameterValue, message: redriveMessage(noCount, "Redrive policy does not contain mandatory attribute: maxReceiveCount.")},
		{name: "no deadLetterTargetArn", policy: noTarget, code: errCodeInvalidParameterValue, message: redriveMessage(noTarget, "Redrive policy does not contain mandatory attribute: deadLetterTargetArn.")},
		{name: "neither member", policy: `{}`, code: errCodeInvalidParameterValue, message: redriveMessage(`{}`, "Redrive policy does not contain mandatory attribute: deadLetterTargetArn.")},
		{name: "blank target", policy: blankTarget, code: errCodeInvalidParameterValue, message: redriveMessage(blankTarget, "Redrive policy does not contain mandatory attribute: deadLetterTargetArn.")},
		{name: "target of spaces", policy: spaceTarget, code: errCodeInvalidParameterValue, message: redriveMessage(spaceTarget, "Redrive policy does not contain mandatory attribute: deadLetterTargetArn.")},
		{name: "JSON that is no object", policy: `[1]`, code: errCodeInvalidParameterValue, message: redriveMessage(`[1]`, "Redrive policy does not contain mandatory attribute: deadLetterTargetArn.")},
		{name: "target nothing created", policy: ghost, code: errCodeInvalidParameterValue, message: redriveMessage(ghost, reasonDeadLetterTargetMissing)},
		{name: "target that is no ARN", policy: notARN, code: errCodeInvalidParameterValue, message: redriveMessage(notARN, reasonDeadLetterTargetMissing)},
		{name: "target in another region", policy: redriveDocument(otherRegionARN, 1), code: errCodeInvalidParameterValue, message: redriveMessage(redriveDocument(otherRegionARN, 1), reasonDeadLetterTargetRegion)},
		{name: "target of another account", policy: redriveDocument(otherAccountARN, 1), code: errCodeInvalidParameterValue, message: redriveMessage(redriveDocument(otherAccountARN, 1), reasonDeadLetterTargetOwner)},
		{name: "standard source to FIFO target", policy: mismatchedToFifo, code: errCodeInvalidParameterValue, message: redriveMessage(mismatchedToFifo, reasonDeadLetterTargetQueueType)},
		{name: "FIFO source to standard target", fifo: true, policy: mismatchedToStandard, code: errCodeInvalidParameterValue, message: redriveMessage(mismatchedToStandard, reasonDeadLetterTargetQueueType)},
	}
}

func (c redriveCase) queueAttributes() map[string]string {
	if c.fifo {
		return map[string]string{queueAttrFifoQueue: attrValueTrue}
	}

	return map[string]string{}
}

func (c redriveCase) queueName(prefix string) string {
	if c.fifo {
		return prefix + ".fifo"
	}

	return prefix
}

func TestMemoryStorage_CreateQueue_RedrivePolicy(t *testing.T) {
	t.Parallel()

	for _, tt := range redriveCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := redriveFixture(t)

			attrs := tt.queueAttributes()
			attrs[queueAttrRedrivePolicy] = tt.policy

			queue, err := s.CreateQueue(t.Context(), tt.queueName("source"), attrs, nil)
			if tt.message != "" {
				assertQueueError(t, err, tt.code, tt.message)

				if _, err := s.GetQueueURL(t.Context(), tt.queueName("source")); err == nil {
					t.Error("a refused create left a queue behind")
				}

				return
			}

			if err != nil {
				t.Fatalf("CreateQueue() error = %v", err)
			}

			if got := allQueueAttributes(t, s, queue.URL)[queueAttrRedrivePolicy]; got != canonicalRedriveDocument(tt.policy, redriveMemberMaxReceiveCount) {
				t.Errorf("RedrivePolicy = %q, want the canonical rendering of %q", got, tt.policy)
			}
		})
	}
}

func TestMemoryStorage_SetQueueAttributes_RedrivePolicy(t *testing.T) {
	t.Parallel()

	const baselineCount = 1

	for _, tt := range redriveCases() {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := redriveFixture(t)

			target := standardTargetARN
			if tt.fifo {
				target = fifoTargetARN
			}

			baseline := tt.queueAttributes()
			baseline[queueAttrRedrivePolicy] = redriveDocument(target, baselineCount)
			url := mustCreateQueue(t, s, tt.queueName("source"), baseline)
			before := allQueueAttributes(t, s, url)

			err := s.SetQueueAttributes(t.Context(), url, map[string]string{queueAttrRedrivePolicy: tt.policy})
			if tt.message != "" {
				assertQueueError(t, err, tt.code, tt.message)

				if after := allQueueAttributes(t, s, url); after[queueAttrRedrivePolicy] != before[queueAttrRedrivePolicy] {
					t.Errorf("a refused write changed RedrivePolicy: %q -> %q", before[queueAttrRedrivePolicy], after[queueAttrRedrivePolicy])
				}

				return
			}

			if err != nil {
				t.Fatalf("SetQueueAttributes() error = %v", err)
			}

			if got := allQueueAttributes(t, s, url)[queueAttrRedrivePolicy]; got != canonicalRedriveDocument(tt.policy, redriveMemberMaxReceiveCount) {
				t.Errorf("RedrivePolicy = %q, want the canonical rendering of %q", got, tt.policy)
			}
		})
	}
}

func TestAdmitsDeadLetterSource(t *testing.T) {
	t.Parallel()

	const (
		sourceARN = "arn:aws:sqs:us-east-1:000000000000:source"
		otherARN  = "arn:aws:sqs:us-east-1:000000000000:other"
	)

	permission := func(name string) string {
		return `{"` + redriveMemberPermission + `":"` + name + `"}`
	}

	tests := []struct {
		name   string
		policy string
		want   bool
	}{
		{name: "no policy", policy: "", want: true},
		{name: "allow all", policy: permission(redrivePermissionAllowAll), want: true},
		{name: "deny all", policy: permission(redrivePermissionDenyAll), want: false},
		{name: "by queue listing the source", policy: `{"redrivePermission":"byQueue","sourceQueueArns":["` + otherARN + `","` + sourceARN + `"]}`, want: true},
		{name: "by queue not listing the source", policy: `{"redrivePermission":"byQueue","sourceQueueArns":["` + otherARN + `"]}`, want: false},
		{name: "by queue with no list", policy: permission(redrivePermissionByQueue), want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := admitsDeadLetterSource(tt.policy, sourceARN); got != tt.want {
				t.Errorf("admitsDeadLetterSource(%q) = %v, want %v", tt.policy, got, tt.want)
			}
		})
	}
}

func TestMemoryStorage_RedrivePolicy_ReadsBackOneRendering(t *testing.T) {
	t.Parallel()

	const want = `{"deadLetterTargetArn":"` + standardTargetARN + `","maxReceiveCount":7}`

	spellings := map[string]string{
		"canonical":      want,
		"count quoted":   `{"deadLetterTargetArn":"` + standardTargetARN + `","maxReceiveCount":"7"}`,
		"other order":    `{"maxReceiveCount":7,"deadLetterTargetArn":"` + standardTargetARN + `"}`,
		"whitespace":     `{ "deadLetterTargetArn" : "` + standardTargetARN + `" , "maxReceiveCount" : "7" }`,
		"several lines":  "{\n  \"deadLetterTargetArn\": \"" + standardTargetARN + "\",\n  \"maxReceiveCount\": 7\n}",
		"padded quoting": `{"deadLetterTargetArn":"` + standardTargetARN + `","maxReceiveCount":" 7 "}`,
	}

	for name, spelling := range spellings {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := redriveFixture(t)

			created := mustCreateQueue(t, s, "spelled-created", map[string]string{queueAttrRedrivePolicy: spelling})
			if got := allQueueAttributes(t, s, created)[queueAttrRedrivePolicy]; got != want {
				t.Errorf("CreateQueue stored %q, want %q", got, want)
			}

			set := mustCreateQueue(t, s, "spelled-set", nil)
			if err := s.SetQueueAttributes(t.Context(), set, map[string]string{queueAttrRedrivePolicy: spelling}); err != nil {
				t.Fatalf("SetQueueAttributes() error = %v", err)
			}

			if got := allQueueAttributes(t, s, set)[queueAttrRedrivePolicy]; got != want {
				t.Errorf("SetQueueAttributes stored %q, want %q", got, want)
			}
		})
	}
}

func allowPolicyArns(count int) string {
	arns := make([]string, count)
	for i := range arns {
		arns[i] = `"arn:aws:sqs:us-east-1:000000000000:rap-source-` + strconv.Itoa(i) + `"`
	}

	return "[" + strings.Join(arns, ",") + "]"
}

func allowPolicyMessage(policy, reason string) string {
	return "Value " + policy + " for parameter RedriveAllowPolicy is invalid. Reason: " + reason
}

func allowByQueue(arns string) string {
	return `{"redrivePermission":"byQueue","sourceQueueArns":` + arns + `}`
}

func allowWith(permission, arns string) string {
	return `{"redrivePermission":"` + permission + `","sourceQueueArns":` + arns + `}`
}

type allowPolicyCase struct {
	name   string
	policy string
	// code and message describe the refusal; an empty message accepts it.
	code, message string
}

var allowPolicyCases = []allowPolicyCase{
	{name: "allowAll", policy: `{"redrivePermission":"allowAll"}`},
	{name: "denyAll", policy: `{"redrivePermission":"denyAll"}`},
	{name: "byQueue with one ARN", policy: allowByQueue(allowPolicyArns(1))},
	{name: "byQueue at the limit", policy: allowByQueue(allowPolicyArns(maxSourceQueueArns))},
	{name: "empty object", policy: `{}`},
	{name: "padded permission", policy: `{"redrivePermission":" denyAll "}`},
	{
		name: "unknown permission", policy: `{"redrivePermission":"allowSome"}`,
		code: errCodeInvalidAttributeValue, message: invalidValue(queueAttrRedriveAllowPolicy) + " Reason: " + reasonRedriveAllowPolicyFormat,
	},
	{
		name: "permission in the wrong case", policy: `{"redrivePermission":"ALLOWALL"}`,
		code: errCodeInvalidAttributeValue, message: invalidValue(queueAttrRedriveAllowPolicy) + " Reason: " + reasonRedriveAllowPolicyFormat,
	},
	{
		name: "permission that is no text", policy: `{"redrivePermission":true}`,
		code: errCodeInvalidAttributeValue, message: invalidValue(queueAttrRedriveAllowPolicy) + " Reason: " + reasonRedriveAllowPolicyFormat,
	},
	{
		name: "list under allowAll", policy: allowWith("allowAll", allowPolicyArns(1)),
		code: errCodeInvalidParameterValue, message: allowPolicyMessage(allowWith("allowAll", allowPolicyArns(1)), reasonRedriveAllowPolicyNeedsQueue),
	},
	{
		name: "list under denyAll", policy: allowWith("denyAll", allowPolicyArns(1)),
		code: errCodeInvalidParameterValue, message: allowPolicyMessage(allowWith("denyAll", allowPolicyArns(1)), reasonRedriveAllowPolicyNeedsQueue),
	},
	{
		name: "list with no permission", policy: `{"sourceQueueArns":` + allowPolicyArns(1) + `}`,
		code: errCodeInvalidParameterValue, message: allowPolicyMessage(`{"sourceQueueArns":`+allowPolicyArns(1)+`}`, reasonRedriveAllowPolicyNeedsQueue),
	},
	{
		name: "byQueue without a list", policy: `{"redrivePermission":"byQueue"}`,
		code: errCodeInvalidParameterValue, message: allowPolicyMessage(`{"redrivePermission":"byQueue"}`, reasonRedriveAllowPolicyByQueue),
	},
	{
		name: "byQueue with an empty list", policy: allowByQueue(`[]`),
		code: errCodeInvalidParameterValue, message: allowPolicyMessage(allowByQueue(`[]`), reasonRedriveAllowPolicyByQueue),
	},
	{
		name: "byQueue past the limit", policy: allowByQueue(allowPolicyArns(maxSourceQueueArns + 1)),
		code: errCodeInvalidParameterValue, message: allowPolicyMessage(allowByQueue(allowPolicyArns(maxSourceQueueArns+1)), reasonRedriveAllowPolicyLimit),
	},
	{
		name: "list entries that are no ARNs", policy: allowByQueue(`[7]`),
		code: errCodeInvalidParameterValue, message: allowPolicyMessage(allowByQueue(`[7]`), reasonRedriveAllowPolicyForm),
	},
	{
		name: "list that is no list", policy: allowByQueue(`"arn:aws:sqs:us-east-1:000000000000:one"`),
		code: errCodeInvalidParameterValue, message: allowPolicyMessage(allowByQueue(`"arn:aws:sqs:us-east-1:000000000000:one"`), reasonRedriveAllowPolicyForm),
	},
	{
		name: "JSON that is no object", policy: `["allowAll"]`,
		code: errCodeInvalidParameterValue, message: allowPolicyMessage(`["allowAll"]`, reasonRedriveAllowPolicyForm),
	},
	{
		name: "source queue of another region", policy: allowByQueue(`["arn:aws:sqs:eu-west-1:000000000000:one"]`),
		code: errCodeInvalidParameterValue, message: allowPolicyMessage(allowByQueue(`["arn:aws:sqs:eu-west-1:000000000000:one"]`), reasonRedriveAllowPolicyRegion),
	},
}

func TestRedriveAllowPolicyRefusals(t *testing.T) {
	t.Parallel()

	for _, tt := range allowPolicyCases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Both write paths judge the document the same way, and a refused
			// write leaves the held permission in force.
			const held = `{"redrivePermission":"denyAll"}`

			s := NewMemoryStorage(testBaseURL)
			url := mustCreateQueue(t, s, "allow-set", map[string]string{queueAttrRedriveAllowPolicy: held})

			setErr := s.SetQueueAttributes(t.Context(), url, map[string]string{queueAttrRedriveAllowPolicy: tt.policy})
			_, createErr := s.CreateQueue(t.Context(), "allow-created", map[string]string{queueAttrRedriveAllowPolicy: tt.policy}, nil)

			if tt.message == "" {
				if setErr != nil || createErr != nil {
					t.Fatalf("set error = %v, create error = %v, want both accepted", setErr, createErr)
				}

				return
			}

			assertQueueError(t, setErr, tt.code, tt.message)
			assertQueueError(t, createErr, tt.code, tt.message)

			if got := allQueueAttributes(t, s, url)[queueAttrRedriveAllowPolicy]; got != held {
				t.Errorf("RedriveAllowPolicy = %q, want the held %q", got, held)
			}

			if _, err := s.GetQueueURL(t.Context(), "allow-created"); err == nil {
				t.Error("a refused create left a queue behind")
			}
		})
	}
}

func TestRedriveAllowPolicy_ReadsBackOneRendering(t *testing.T) {
	t.Parallel()

	const source = "arn:aws:sqs:us-east-1:000000000000:permission-source"

	tests := []struct{ name, supplied, want string }{
		{name: "spaced", supplied: `{ "redrivePermission" : "denyAll" }`, want: `{"redrivePermission":"denyAll"}`},
		{
			name:     "other order",
			supplied: `{"sourceQueueArns": ["` + source + `"], "redrivePermission": "byQueue"}`,
			want:     `{"redrivePermission":"byQueue","sourceQueueArns":["` + source + `"]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage(testBaseURL)
			url := mustCreateQueue(t, s, "permission", map[string]string{queueAttrRedriveAllowPolicy: tt.supplied})

			if got := allQueueAttributes(t, s, url)[queueAttrRedriveAllowPolicy]; got != tt.want {
				t.Errorf("RedriveAllowPolicy = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMemoryStorage_DocumentAttributes_MalformedJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		attribute string
		value     string
		want      string
	}{
		{name: "policy not JSON", attribute: attrPolicy, value: "not a policy", want: invalidValue(attrPolicy)},
		{name: "policy truncated", attribute: attrPolicy, value: `{"Version":`, want: invalidValue(attrPolicy)},
		{name: "redrive policy plain text", attribute: queueAttrRedrivePolicy, value: "not a document", want: invalidValue(queueAttrRedrivePolicy) + " Reason: " + reasonRedrivePolicyNotMap},
		{name: "redrive policy truncated", attribute: queueAttrRedrivePolicy, value: `{"deadLetterTargetArn": `, want: invalidValue(queueAttrRedrivePolicy) + " Reason: " + reasonRedrivePolicyNotMap},
		{name: "redrive policy bare word", attribute: queueAttrRedrivePolicy, value: "deadLetterTargetArn", want: invalidValue(queueAttrRedrivePolicy) + " Reason: " + reasonRedrivePolicyNotMap},
		{name: "allow policy plain text", attribute: queueAttrRedriveAllowPolicy, value: "allowAll", want: invalidValue(queueAttrRedriveAllowPolicy) + " Reason: " + reasonRedriveAllowPolicyFormat},
		{name: "allow policy truncated", attribute: queueAttrRedriveAllowPolicy, value: `{"redrivePermission":`, want: invalidValue(queueAttrRedriveAllowPolicy) + " Reason: " + reasonRedriveAllowPolicyFormat},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := NewMemoryStorage(testBaseURL)
			url := mustCreateQueue(t, s, "held", nil)

			assertQueueError(t, s.SetQueueAttributes(t.Context(), url, map[string]string{tt.attribute: tt.value}), errCodeInvalidAttributeValue, tt.want)

			_, err := s.CreateQueue(t.Context(), "created", map[string]string{tt.attribute: tt.value}, nil)
			assertQueueError(t, err, errCodeInvalidAttributeValue, tt.want)

			// An empty value removes the document rather than being judged.
			if err := s.SetQueueAttributes(t.Context(), url, map[string]string{tt.attribute: ""}); err != nil {
				t.Errorf("SetQueueAttributes(empty %s) error = %v", tt.attribute, err)
			}
		})
	}
}

// Both redrive documents named unreadably are refused for the permission one,
// whichever way the map was written.
func TestValidateQueueAttributes_UnreadableRedriveDocuments(t *testing.T) {
	t.Parallel()

	attrs := map[string]string{queueAttrRedrivePolicy: "garbage", queueAttrRedriveAllowPolicy: "garbage"}

	for range 20 {
		assertQueueError(t, validateQueueAttributes(attrs, true, false), errCodeInvalidAttributeValue,
			invalidValue(queueAttrRedriveAllowPolicy)+" Reason: "+reasonRedriveAllowPolicyFormat)
	}
}
