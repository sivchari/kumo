package firehose

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
	"github.com/google/uuid"
)

// How Firehose invokes a Lambda function that transforms records, unless the
// processor says otherwise.
const (
	defaultLambdaRetries     = 3
	defaultLambdaBufferBytes = 1 << 20
	lambdaRetryDelay         = time.Second
)

// The results of a transformed record.
const (
	resultOk               = "Ok"
	resultDropped          = "Dropped"
	resultProcessingFailed = "ProcessingFailed"
)

// The codes of the records that a transformation did not process.
// See https://docs.aws.amazon.com/firehose/latest/dev/monitoring-with-cloudwatch-logs.html
const (
	errorLambdaInvocation = "Lambda.InvocationFailure"
	errorLambdaNotFound   = "Lambda.ResourceNotFound"
	errorLambdaFunction   = "Lambda.FunctionError"
	errorLambdaResponse   = "Lambda.JsonProcessingException"
	errorLambdaData       = "Lambda.JsonMappingException"
	errorLambdaMissing    = "Lambda.MissingRecordId"
	errorLambdaDuplicated = "Lambda.DuplicatedRecordId"
	errorLambdaStatus     = "Lambda.ProcessingFailedStatus"
)

// ErrFunctionNotFound is what Functions reports of a function that does not
// exist.
var ErrFunctionNotFound = errors.New("firehose: Lambda function not found")

var errNoFunctions = errors.New("firehose: there is no Lambda service to invoke")

// Functions invokes the Lambda functions that transform records.
type Functions interface {
	// InvokeFunction invokes a function synchronously. functionError is set
	// when the function ran and failed, and err when it did not run.
	InvokeFunction(ctx context.Context, functionARN string, payload []byte) (result []byte, functionError string, err error)
}

// transformation is the Lambda processor of a destination.
type transformation struct {
	function string
	retries  int
	// batchBytes is the size of the records of one invocation.
	batchBytes int
}

func transformationOf(parameters map[types.ProcessorParameterName]string) transformation {
	lambda := transformation{
		function:   parameters[types.ProcessorParameterNameLambdaArn],
		retries:    defaultLambdaRetries,
		batchBytes: defaultLambdaBufferBytes,
	}

	if retries, err := strconv.Atoi(parameters[types.ProcessorParameterNameLambdaNumberOfRetries]); err == nil {
		lambda.retries = retries
	}

	if size, err := strconv.ParseFloat(parameters[types.ProcessorParameterNameBufferSizeInMb], 64); err == nil {
		lambda.batchBytes = int(size * (1 << 20))
	}

	return lambda
}

// transform hands the records to the Lambda function of the destination, and
// keeps what it returns for them. It fails only when ctx ends.
func (p *processed) transform(ctx context.Context, to Targets, plan *deliveryPlan) error {
	parameters, ok := plan.processor(types.ProcessorTypeLambda)
	if !ok {
		return nil
	}

	lambda := transformationOf(parameters)
	remaining := p.records
	p.records = nil

	for len(remaining) > 0 {
		count := filling(remaining, lambda.batchBytes)
		if count == 0 {
			count = len(remaining)
		}

		if err := p.invoke(ctx, to, plan, lambda, remaining[:count]); err != nil {
			return err
		}

		remaining = remaining[count:]
	}

	return nil
}

// invoke transforms one batch, retrying an invocation that fails as a whole.
func (p *processed) invoke(ctx context.Context, to Targets, plan *deliveryPlan, lambda transformation, batch []StoredRecord) error {
	payload, err := json.Marshal(transformationEventOf(plan, batch))
	if err != nil {
		return fmt.Errorf("failed to encode the records: %w", err)
	}

	for attempt := 1; ; attempt++ {
		records, code, message := invocation(ctx, to, lambda.function, payload)

		if ctx.Err() != nil {
			return fmt.Errorf("transformation canceled: %w", ctx.Err())
		}

		if code == "" {
			p.apply(lambda.function, batch, records)

			return nil
		}

		if attempt > lambda.retries {
			for _, record := range batch {
				p.fail(record, lambda.function, code, message, attempt)
			}

			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("transformation canceled: %w", ctx.Err())
		case <-time.After(lambdaRetryDelay):
		}
	}
}

// invocation invokes the function once. code is empty when it answered with
// records, and says otherwise how the invocation failed.
func invocation(ctx context.Context, to Targets, function string, payload []byte) (records []transformedRecord, code, message string) {
	if to.Functions == nil {
		return nil, errorLambdaInvocation, errNoFunctions.Error()
	}

	result, functionError, err := to.Functions.InvokeFunction(ctx, function, payload)

	var response transformationResponse

	switch {
	case errors.Is(err, ErrFunctionNotFound):
		return nil, errorLambdaNotFound,
			"The specified Lambda function does not exist. Use a different function that does exist."
	case err != nil:
		return nil, errorLambdaInvocation, err.Error()
	case functionError != "":
		return nil, errorLambdaFunction, "The Lambda function was successfully invoked but it returned an error result."
	case json.Unmarshal(result, &response) != nil || response.Records == nil:
		return nil, errorLambdaResponse, "There was an error parsing returned records from the Lambda function. " +
			"Ensure that the returned records follow the status model required by Amazon Data Firehose."
	default:
		return response.Records, "", ""
	}
}

func transformationEventOf(plan *deliveryPlan, batch []StoredRecord) transformationEvent {
	event := transformationEvent{
		InvocationID:      uuid.NewString(),
		DeliveryStreamARN: plan.arn,
		Records:           make([]transformationRecord, len(batch)),
	}

	// arn:partition:service:region:account:resource
	if parts := strings.Split(plan.arn, ":"); len(parts) > 3 {
		event.Region = parts[3]
	}

	for i, record := range batch {
		event.Records[i] = transformationRecord{
			RecordID:                    record.RecordID,
			ApproximateArrivalTimestamp: record.Received.UnixMilli(),
			Data:                        record.Data,
		}
	}

	return event
}

// apply gives every record of a batch what the function returned under its ID.
func (p *processed) apply(function string, batch []StoredRecord, answers []transformedRecord) {
	byID := make(map[string][]transformedRecord, len(answers))
	for _, answer := range answers {
		byID[answer.RecordID] = append(byID[answer.RecordID], answer)
	}

	for _, record := range batch {
		switch found := byID[record.RecordID]; {
		case len(found) == 0:
			p.fail(record, function, errorLambdaMissing,
				"One or more record IDs were not returned. Ensure that the Lambda function returns all received record IDs.", 1)
		case len(found) > 1:
			p.fail(record, function, errorLambdaDuplicated,
				"Multiple records were returned with the same record ID. "+
					"Ensure that the Lambda function returns unique record IDs for each record.", 1)
		default:
			p.applyAnswer(function, record, found[0])
		}
	}
}

// applyAnswer does with record what the one answer for it says.
func (p *processed) applyAnswer(function string, record StoredRecord, answer transformedRecord) {
	data, err := base64.StdEncoding.DecodeString(answer.Data)

	switch {
	case answer.Result == resultDropped:
	case answer.Result == resultProcessingFailed:
		p.fail(record, function, errorLambdaStatus, "ProcessingFailed status set for record", 1)
	case answer.Result != resultOk:
		p.fail(record, function, errorLambdaResponse, "The result of a record is not Ok, Dropped or ProcessingFailed.", 1)
	case err != nil:
		p.fail(record, function, errorLambdaData,
			"There was an error parsing returned records from the Lambda function. Ensure that data field is base-64 encoded.", 1)
	default:
		record.Data = data
		p.records = append(p.records, record)
	}
}

// fail keeps record, as it was handed to the function, for the error output.
func (p *processed) fail(record StoredRecord, function, code, message string, attempts int) {
	p.failed = append(p.failed, failedRecord{
		record: record, code: code, message: message, attempts: attempts, lambdaARN: function,
	})
}
