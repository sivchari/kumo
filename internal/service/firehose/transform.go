package firehose

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
)

// errorProcessingFailed is the code of a record that a processor of kumo could
// not process.
const errorProcessingFailed = "DataProcessing.ProcessingFailed"

// processed is what the processing of a batch of records leaves: those to
// deliver, and those for the error output.
type processed struct {
	records []StoredRecord
	failed  []failedRecord
}

// process runs the processors of the destination over batch and returns the
// writes that deliver the result. It fails only when ctx ends.
func process(ctx context.Context, to Targets, plan *deliveryPlan, batch []StoredRecord) ([]*pendingWrite, error) {
	result := processed{records: batch}

	result.decompress(plan)
	result.extractMessages(plan)

	if err := result.transform(ctx, to, plan); err != nil {
		return nil, err
	}

	result.delimit(plan)

	return result.writes(plan, batch[0]), nil
}

// writes returns the writes of the processed batch, whose oldest record is
// first.
func (p *processed) writes(plan *deliveryPlan, first StoredRecord) []*pendingWrite {
	var writes []*pendingWrite

	at := first.Received.In(plan.zone)

	if len(p.records) > 0 {
		var body []byte
		for _, record := range p.records {
			body = append(body, record.Data...)
		}

		writes = append(writes, newObject(plan, &plan.bucket, dataPrefix(plan.bucket.prefix, at), at, body))
	}

	if len(p.failed) > 0 {
		location := &plan.bucket
		prefix := errorPrefix(location, at)
		writes = append(writes, newObject(plan, location, prefix, at, errorLines(p.failed, time.Now())))
	}

	return writes
}

// processor returns the parameters of the processor of the type, if the
// destination has one.
func (p *deliveryPlan) processor(kind types.ProcessorType) (map[types.ProcessorParameterName]string, bool) {
	for _, processor := range p.processing {
		if processor.Type != kind {
			continue
		}

		parameters := make(map[types.ProcessorParameterName]string, len(processor.Parameters))
		for _, parameter := range processor.Parameters {
			parameters[parameter.ParameterName] = deref(parameter.ParameterValue)
		}

		return parameters, true
	}

	return nil, false
}

// rewrite replaces the data of every record by what change returns for it. A
// record for which change returns no data is dropped, and one for which it
// fails goes to the error output.
func (p *processed) rewrite(change func([]byte) ([]byte, error)) {
	kept := make([]StoredRecord, 0, len(p.records))

	for _, record := range p.records {
		data, err := change(record.Data)
		if err != nil {
			p.failed = append(p.failed, failedRecord{record: record, code: errorProcessingFailed, message: err.Error(), attempts: 1})

			continue
		}

		if data != nil {
			record.Data = data
			kept = append(kept, record)
		}
	}

	p.records = kept
}

// decompress undoes the compression of the records, as CloudWatch Logs sends
// them.
func (p *processed) decompress(plan *deliveryPlan) {
	if _, ok := plan.processor(types.ProcessorTypeDecompression); !ok {
		return
	}

	p.rewrite(func(data []byte) ([]byte, error) {
		reader, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("the record is not compressed with GZIP: %w", err)
		}

		plain, err := io.ReadAll(reader)
		if err != nil {
			return nil, fmt.Errorf("the record is not compressed with GZIP: %w", err)
		}

		return plain, nil
	})
}

// extractMessages replaces a record of CloudWatch Logs by the messages of its
// log events, a line each, and drops a control message.
func (p *processed) extractMessages(plan *deliveryPlan) {
	parameters, ok := plan.processor(types.ProcessorTypeCloudWatchLogProcessing)
	if !ok || !strings.EqualFold(parameters[types.ProcessorParameterNameDataMessageExtraction], "true") {
		return
	}

	p.rewrite(func(data []byte) ([]byte, error) {
		var batch struct {
			MessageType string `json:"messageType"`
			LogEvents   []struct {
				Message string `json:"message"`
			} `json:"logEvents"`
		}

		if err := json.Unmarshal(data, &batch); err != nil {
			return nil, fmt.Errorf("the record is not a CloudWatch Logs message: %w", err)
		}

		if batch.MessageType == "CONTROL_MESSAGE" {
			return nil, nil
		}

		var messages []byte
		for _, event := range batch.LogEvents {
			messages = append(append(messages, event.Message...), '\n')
		}

		return messages, nil
	})
}

// delimit appends the delimiter to every record, a new line unless another is
// configured. The delimiter may be written with the escapes of a string.
func (p *processed) delimit(plan *deliveryPlan) {
	parameters, ok := plan.processor(types.ProcessorTypeAppendDelimiterToRecord)
	if !ok {
		return
	}

	delimiter := "\n"
	if configured := parameters[types.ProcessorParameterNameDelimiter]; configured != "" {
		delimiter = strings.NewReplacer(`\n`, "\n", `\r`, "\r", `\t`, "\t", `\\`, `\`).Replace(configured)
	}

	p.rewrite(func(data []byte) ([]byte, error) {
		return append(append([]byte{}, data...), delimiter...), nil
	})
}

// warnProcessors says which processors of a destination kumo does not run.
func warnProcessors(stream string, processors []types.Processor) {
	for _, processor := range processors {
		if processor.Type == types.ProcessorTypeRecordDeAggregation || processor.Type == types.ProcessorTypeMetadataExtraction {
			slog.Warn("firehose: records are delivered without this processor",
				"deliveryStream", stream, "processor", processor.Type)
		}
	}
}
