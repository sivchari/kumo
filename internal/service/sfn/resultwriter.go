package sfn

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
)

// ResultWriter.Resource. Only s3:putObject is implemented.
const resultWriterResourceS3PutObject = "arn:aws:states:::s3:putObject"

// The objects of an export, under a folder named after the Map Run. kumo writes
// one result file per status, and none for the items that were never started.
const (
	resultWriterManifestName  = "manifest.json"
	resultWriterSucceededFile = "SUCCEEDED_0.json"
	resultWriterFailedFile    = "FAILED_0.json"
)

// errorStatesResultWriterFailed is reported when the results cannot be written.
const errorStatesResultWriterFailed = "States.ResultWriterFailed"

// ResultWriter.WriterConfig.OutputType values.
const (
	resultWriterOutputTypeJSON  = "JSON"
	resultWriterOutputTypeJSONL = "JSONL"
)

// ResultWriter.WriterConfig.Transformation values.
const (
	resultWriterTransformationCompact = "COMPACT"
	resultWriterTransformationFlatten = "FLATTEN"
	resultWriterTransformationNone    = "NONE"
)

// resultWriterDef is the decoded ResultWriter field. JSON tags are
// lowerCamelCase; see itemBatcherDef in itembatcher.go for why.
type resultWriterDef struct {
	Resource     string          `json:"resource"`
	Parameters   map[string]any  `json:"parameters"`
	WriterConfig json.RawMessage `json:"writerConfig"`
}

// resultWriterConfig is the decoded ResultWriter.WriterConfig field.
type resultWriterConfig struct {
	OutputType     string `json:"outputType"`
	Transformation string `json:"transformation"`
}

// mapRunResults is what a Map Run's units came to.
type mapRunResults struct {
	mapRunArn string
	units     []mapUnit
	results   []mapUnitResult
}

// writeMapResultToS3 exports the results of a Map Run as result files and a
// manifest that names them, and returns the Map state's output,
// {MapRunArn, ResultWriterDetails: {Bucket, Key}}.
func writeMapResultToS3(ctx context.Context, e *executionEngine, raw json.RawMessage, run mapRunResults, mapInput string) (string, error) {
	var def resultWriterDef
	if err := json.Unmarshal(raw, &def); err != nil {
		return "", fmt.Errorf("parse ResultWriter: %w", err)
	}

	if def.Resource != resultWriterResourceS3PutObject {
		return "", fmt.Errorf("unsupported ResultWriter resource %q", def.Resource)
	}

	params, err := resolveParameters(def.Parameters, mapInput, contextObjectFrom(ctx))
	if err != nil {
		return "", fmt.Errorf("resolve ResultWriter Parameters: %w", err)
	}

	bucket, _ := params["Bucket"].(string)
	prefix, _ := params["Prefix"].(string)

	if bucket == "" {
		return "", fmt.Errorf("resultWriter s3:putObject requires Parameters.Bucket")
	}

	var cfg resultWriterConfig
	if len(def.WriterConfig) > 0 {
		if err := json.Unmarshal(def.WriterConfig, &cfg); err != nil {
			return "", fmt.Errorf("parse ResultWriter WriterConfig: %w", err)
		}
	}

	files, err := resultWriterFiles(run, cfg)
	if err != nil {
		return "", fmt.Errorf("resultWriter: %w", err)
	}

	key, err := e.writeResultFiles(ctx, bucket, resultWriterFolder(prefix, run.mapRunArn), run.mapRunArn, files)
	if err != nil {
		return "", &failStateError{errorName: errorStatesResultWriterFailed, cause: err.Error()}
	}

	return marshalResultWriterOutput(bucket, key, run.mapRunArn)
}

// resultWriterFolder is where the objects of a Map Run go: a folder under
// prefix named after the run.
func resultWriterFolder(prefix, mapRunArn string) string {
	run := mapRunArn[strings.LastIndex(mapRunArn, ":")+1:]
	if run == "" {
		run = uuid.NewString()
	}

	if prefix == "" {
		return run + "/"
	}

	return strings.TrimSuffix(prefix, "/") + "/" + run + "/"
}

// resultFile is the content of one result file of a status.
type resultFile struct {
	status string
	name   string
	body   []byte
}

// resultWriterFiles builds the result files of the statuses that have results.
// Transformation NONE, the default, records each child execution; COMPACT and
// FLATTEN keep only the outputs of those that succeeded.
func resultWriterFiles(run mapRunResults, cfg resultWriterConfig) ([]resultFile, error) {
	var succeeded, failed []json.RawMessage

	transformation := strings.ToUpper(cfg.Transformation)

	for i := range run.results {
		result := &run.results[i]

		record, err := childExecutionRecord(run.mapRunArn, run.units[i].input, result)
		if err != nil {
			return nil, err
		}

		switch {
		case result.err != nil:
			failed = append(failed, record)
		case transformation == resultWriterTransformationCompact || transformation == resultWriterTransformationFlatten:
			succeeded = append(succeeded, result.output)
		default:
			succeeded = append(succeeded, record)
		}
	}

	switch transformation {
	case "", resultWriterTransformationNone, resultWriterTransformationCompact:
	case resultWriterTransformationFlatten:
		succeeded = flattenResultWriterOutputs(succeeded)
	default:
		return nil, fmt.Errorf("unsupported WriterConfig.Transformation %q", cfg.Transformation)
	}

	var files []resultFile

	for _, file := range []struct {
		status, name string
		entries      []json.RawMessage
	}{
		{string(ExecutionStatusSucceeded), resultWriterSucceededFile, succeeded},
		{string(ExecutionStatusFailed), resultWriterFailedFile, failed},
	} {
		if len(file.entries) == 0 {
			continue
		}

		body, err := marshalResultWriterBody(file.entries, cfg.OutputType)
		if err != nil {
			return nil, err
		}

		files = append(files, resultFile{status: file.status, name: file.name, body: body})
	}

	return files, nil
}

// childExecutionRecord describes a unit as the child workflow execution AWS
// would have run for it.
func childExecutionRecord(mapRunArn, input string, result *mapUnitResult) (json.RawMessage, error) {
	name := uuid.NewString()
	// A Map Run's ARN ends in the state machine of its children and its own id.
	machine := mapRunArn[:max(strings.LastIndex(mapRunArn, ":"), 0)]
	included := map[string]any{"Included": true}

	record := map[string]any{
		fieldExecutionArn: strings.Replace(machine, ":mapRun:", ":execution:", 1) + ":" + name,
		"StateMachineArn": strings.Replace(machine, ":mapRun:", ":stateMachine:", 1),
		fieldName:         name,
		fieldInput:        input,
		"InputDetails":    included,
		"RedriveCount":    0,
		fieldStartDate:    result.started.UTC().Format(contextTimeLayout),
		"StopDate":        result.stopped.UTC().Format(contextTimeLayout),
	}

	if result.err == nil {
		record["Status"] = ExecutionStatusSucceeded
		record[fieldOutput] = string(result.output)
		record["OutputDetails"] = included
		record["RedriveStatus"] = "NOT_REDRIVABLE"
		record["RedriveStatusReason"] = "Execution is SUCCEEDED and cannot be redriven"
	} else {
		record["Status"] = ExecutionStatusFailed
		record["Error"] = executionErrorCode(result.err)
		record["Cause"] = executionErrorCause(result.err)
		record["RedriveStatus"] = "REDRIVABLE_BY_MAP_RUN"
	}

	encoded, err := json.Marshal(record)
	if err != nil {
		return nil, fmt.Errorf("marshal child execution: %w", err)
	}

	return encoded, nil
}

// writeResultFiles writes the result files and then the manifest, so that a
// manifest names only objects that exist. It returns the manifest's key.
func (e *executionEngine) writeResultFiles(ctx context.Context, bucket, folder, mapRunArn string, files []resultFile) (string, error) {
	named := map[ExecutionStatus][]any{
		ExecutionStatusSucceeded: {}, ExecutionStatusFailed: {}, "PENDING": {},
	}

	for _, file := range files {
		key := folder + file.name

		if err := e.putS3Object(ctx, bucket, key, file.body); err != nil {
			return "", err
		}

		status := ExecutionStatus(file.status)
		named[status] = append(named[status], map[string]any{fieldKey: key, "Size": len(file.body)})
	}

	manifest, err := json.Marshal(map[string]any{
		"DestinationBucket": bucket,
		"MapRunArn":         mapRunArn,
		"ResultFiles":       named,
	})
	if err != nil {
		return "", fmt.Errorf("marshal manifest: %w", err)
	}

	key := folder + resultWriterManifestName

	if err := e.putS3Object(ctx, bucket, key, manifest); err != nil {
		return "", err
	}

	return key, nil
}

// flattenResultWriterOutputs splices array-valued entries' elements into the
// result; other entries pass through unchanged.
func flattenResultWriterOutputs(outputs []json.RawMessage) []json.RawMessage {
	flattened := make([]json.RawMessage, 0, len(outputs))

	for _, out := range outputs {
		var elems []json.RawMessage
		if json.Unmarshal(out, &elems) == nil {
			flattened = append(flattened, elems...)

			continue
		}

		flattened = append(flattened, out)
	}

	return flattened
}

// marshalResultWriterBody serializes entries per WriterConfig.OutputType:
// "" or JSON (the default) as a single JSON array document; JSONL as
// newline-delimited JSON documents, one per entry.
func marshalResultWriterBody(entries []json.RawMessage, outputType string) ([]byte, error) {
	switch strings.ToUpper(outputType) {
	case "", resultWriterOutputTypeJSON:
		body, err := json.Marshal(entries)
		if err != nil {
			return nil, fmt.Errorf("marshal ResultWriter output: %w", err)
		}

		return body, nil
	case resultWriterOutputTypeJSONL:
		var buf bytes.Buffer

		for _, entry := range entries {
			buf.Write(entry)
			buf.WriteByte('\n')
		}

		return buf.Bytes(), nil
	default:
		return nil, fmt.Errorf("unsupported WriterConfig.OutputType %q", outputType)
	}
}

// marshalResultWriterOutput builds the Map state's
// {MapRunArn, ResultWriterDetails: {Bucket, Key}} output. Uses a plain map
// so the wire keys need not be exempted from tagliatelle.
func marshalResultWriterOutput(bucket, key, mapRunArn string) (string, error) {
	result := map[string]any{
		"ResultWriterDetails": map[string]any{
			"Bucket": bucket,
			fieldKey: key,
		},
	}

	if mapRunArn != "" {
		result["MapRunArn"] = mapRunArn
	}

	encoded, err := json.Marshal(result)
	if err != nil {
		return "", fmt.Errorf("marshal ResultWriter result: %w", err)
	}

	return string(encoded), nil
}

// putS3Object writes an object to kumo's own S3 service using the same
// path-style addressing S3 itself registers its routes under
// (PUT /{bucket}/{key}).
func (e *executionEngine) putS3Object(ctx context.Context, bucket, key string, body []byte) error {
	url := fmt.Sprintf("%s/%s/%s", e.selfURL(), bucket, key)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create request for s3://%s/%s: %w", bucket, key, err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := e.client.Do(req)
	if err != nil {
		return fmt.Errorf("put s3://%s/%s: %w", bucket, key, err)
	}

	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read response for put s3://%s/%s: %w", bucket, key, err)
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("put s3://%s/%s: unexpected status %d: %s", bucket, key, resp.StatusCode, string(respBody))
	}

	return nil
}
