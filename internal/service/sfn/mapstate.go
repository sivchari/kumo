package sfn

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// processorConfig is a Map state's ItemProcessor.ProcessorConfig, which
// selects Inline vs Distributed processing. JSON tags are lowerCamelCase;
// see itemBatcherDef in itembatcher.go for why.
type processorConfig struct {
	Mode          string `json:"mode"`
	ExecutionType string `json:"executionType"`
}

// ProcessorConfig.Mode values.
const (
	mapProcessorModeInline      = "INLINE"
	mapProcessorModeDistributed = "DISTRIBUTED"
)

// executeMapStateWithPolicy executes a Map state's full standard field
// pipeline. Map's "Parameters" field is the deprecated alias for
// ItemSelector, not the standard effective-input Payload Template, so it
// is deliberately not folded into InputPath here (see resolveEffectiveInput).
func (e *executionEngine) executeMapStateWithPolicy(ctx context.Context, name string, state *stateDefinition, input string) (string, string, error) {
	effectiveInput, err := applyInputPath(state.InputPath, input, contextObjectFrom(ctx))
	if err != nil {
		return "", "", fmt.Errorf("map state %q: %w", name, err)
	}

	return e.runRetryCatchResultPipeline(ctx, name, state, input, func(ctx context.Context) (string, error) {
		return e.executeMapState(ctx, name, state, effectiveInput)
	})
}

// executeMapState resolves a Map state's item list, applies ItemSelector,
// groups items into processor units, and runs every unit through
// ItemProcessor (or its legacy alias Iterator). Both Inline and Distributed
// mode run each unit in-process rather than as a real child execution; a
// Distributed-mode run is still recorded as a queryable Map Run.
func (e *executionEngine) executeMapState(ctx context.Context, name string, state *stateDefinition, input string) (string, error) {
	processor, err := itemProcessorDefinition(state)
	if err != nil {
		return "", fmt.Errorf("map state %q: %w", name, err)
	}

	if err := requireDistributedModeForFields(state, processor); err != nil {
		return "", fmt.Errorf("map state %q: %w", name, err)
	}

	items, err := resolveMapItems(ctx, e, state, input)
	if err != nil {
		return "", fmt.Errorf("map state %q: %w", name, err)
	}

	selector, err := itemSelector(state)
	if err != nil {
		return "", fmt.Errorf("map state %q: %w", name, err)
	}

	items, err = applyItemSelector(selector, items, input, contextObjectFrom(ctx))
	if err != nil {
		return "", fmt.Errorf("map state %q: %w", name, err)
	}

	units, err := buildProcessorUnits(state.ItemBatcher, items, input, contextObjectFrom(ctx))
	if err != nil {
		return "", fmt.Errorf("map state %q: %w", name, err)
	}

	return e.runMapProcessorUnits(ctx, name, state, processor, units, len(items), input)
}

// itemSelector returns the Map state's ItemSelector, or the Parameters that
// older definitions have in its place.
func itemSelector(state *stateDefinition) (json.RawMessage, error) {
	if len(state.ItemSelector) > 0 || state.Parameters == nil {
		return state.ItemSelector, nil
	}

	raw, err := json.Marshal(state.Parameters)
	if err != nil {
		return nil, fmt.Errorf("marshal Parameters: %w", err)
	}

	return raw, nil
}

// runMapProcessorUnits runs every processor unit and shapes the Map
// state's output: item-output array, or -- when ResultWriter is set --
// ResultWriterDetails{Bucket, Key}. Also records a Map Run for a
// Distributed-mode processor, whose ARN is included in ResultWriter output.
func (e *executionEngine) runMapProcessorUnits(ctx context.Context, name string, state *stateDefinition, processor *stateMachineDefinition, units []mapUnit, totalItems int, input string) (_ string, err error) {
	tolerance, err := resolveMapTolerance(state, input)
	if err != nil {
		return "", fmt.Errorf("map state %q: %w", name, err)
	}

	maxConcurrency, err := resolveMaxConcurrency(state, input)
	if err != nil {
		return "", fmt.Errorf("map state %q: %w", name, err)
	}

	mapRunArn := e.startMapRunIfDistributed(ctx, name, processor, maxConcurrency, tolerance)

	unitCtx, recordEnd := mapStateEvents(ctx, name, mapRunArn, isDistributedMode(processor), totalItems)

	itemCtx, cancel := context.WithCancel(unitCtx)
	defer cancel()

	returned := false
	defer e.failAbandonedMapRun(&returned, mapRunArn, units, totalItems)
	// A panic unwinding through here is not the end of the Map state.
	defer func() {
		if returned {
			recordEnd(err)
		}
	}()

	results, err := runMapUnits(itemCtx, e, processor, units, maxConcurrency, tolerance.enabled(), cancel)
	returned = true

	if err != nil {
		e.finishMapRunIfDistributed(mapRunArn, mapRunStatusFailed, units, nil, totalItems)

		return "", fmt.Errorf("map state %q: %w", name, err)
	}

	outputs, failedItems := collectMapResults(units, results)

	if tolerance.enabled() && tolerance.exceeds(failedItems, totalItems) {
		e.finishMapRunIfDistributed(mapRunArn, mapRunStatusFailed, units, results, totalItems)

		return "", &failStateError{
			errorName: errorStatesExceedToleratedFailureThreshold,
			cause: fmt.Sprintf(
				"map state %q: %d of %d items failed, exceeding the configured tolerated failure threshold",
				name, failedItems, totalItems,
			),
		}
	}

	e.finishMapRunIfDistributed(mapRunArn, mapRunStatusSucceeded, units, results, totalItems)

	result, err := e.mapStateResult(ctx, state, outputs, input, mapRunResults{mapRunArn: mapRunArn, units: units, results: results})
	if err != nil {
		return "", fmt.Errorf("map state %q: %w", name, err)
	}

	return result, nil
}

// mapStateResult is the item outputs as an array or, with ResultWriter, where
// they were written.
func (e *executionEngine) mapStateResult(
	ctx context.Context, state *stateDefinition, outputs []json.RawMessage, input string, run mapRunResults,
) (string, error) {
	if len(state.ResultWriter) > 0 {
		return writeMapResultToS3(ctx, e, state.ResultWriter, run, input)
	}

	result, err := json.Marshal(outputs)
	if err != nil {
		return "", fmt.Errorf("marshal item outputs: %w", err)
	}

	return string(result), nil
}

// resolveMaxConcurrency resolves a Map state's MaxConcurrency, preferring
// MaxConcurrencyPath over the static value when both are set.
func resolveMaxConcurrency(state *stateDefinition, input string) (int, error) {
	if state.MaxConcurrencyPath == "" {
		return state.MaxConcurrency, nil
	}

	n, err := resolveNumberPath(state.MaxConcurrencyPath, input)
	if err != nil {
		return 0, fmt.Errorf("resolve MaxConcurrencyPath: %w", err)
	}

	return int(n), nil
}

// collectMapResults turns per-unit results into the Map state's output
// array and the total count of failed dataset items. A failed unit
// contributes a JSON null (not omitted), so the output array length always
// matches the unit count -- an emulator simplification since AWS does not
// document this shape for a partially-failed Map Run.
func collectMapResults(units []mapUnit, results []mapUnitResult) (outputs []json.RawMessage, failedItems int) {
	outputs = make([]json.RawMessage, len(results))

	for i, r := range results {
		if r.err != nil {
			failedItems += units[i].itemCount
			outputs[i] = json.RawMessage("null")

			continue
		}

		outputs[i] = r.output
	}

	return outputs, failedItems
}

// itemProcessorDefinition returns the Map state's sub-state-machine.
// Iterator is the legacy alias for ItemProcessor; if both are present,
// ItemProcessor takes precedence.
func itemProcessorDefinition(state *stateDefinition) (*stateMachineDefinition, error) {
	switch {
	case state.ItemProcessor != nil:
		return state.ItemProcessor, nil
	case state.Iterator != nil:
		return state.Iterator, nil
	default:
		return nil, fmt.Errorf("map state requires ItemProcessor or Iterator")
	}
}

// isDistributedMode reports whether a Map state's ItemProcessor runs in
// Distributed mode. An absent ProcessorConfig, or a Mode other than
// "DISTRIBUTED", is Inline mode -- ASL's own documented default.
func isDistributedMode(processor *stateMachineDefinition) bool {
	return processor.ProcessorConfig != nil && strings.EqualFold(processor.ProcessorConfig.Mode, mapProcessorModeDistributed)
}

// requireDistributedModeForFields enforces AWS's rule that ItemReader,
// ItemBatcher, ResultWriter, ToleratedFailurePercentage, and
// ToleratedFailureCount are Distributed-mode-only Map state fields.
// validateMapDistributedFields (validate.go) reports the same rule at
// definition time.
func requireDistributedModeForFields(state *stateDefinition, processor *stateMachineDefinition) error {
	if isDistributedMode(processor) {
		return nil
	}

	fields := distributedOnlyFieldsSet(state)
	if len(fields) == 0 {
		return nil
	}

	return fmt.Errorf(
		"%s require ItemProcessor.ProcessorConfig.Mode %q",
		strings.Join(fields, ", "), mapProcessorModeDistributed,
	)
}

// distributedOnlyFieldsSet lists which of the Distributed-mode-only Map
// fields are present on state.
func distributedOnlyFieldsSet(state *stateDefinition) []string {
	var fields []string

	if len(state.ItemReader) > 0 {
		fields = append(fields, "ItemReader")
	}

	if len(state.ItemBatcher) > 0 {
		fields = append(fields, "ItemBatcher")
	}

	if len(state.ResultWriter) > 0 {
		fields = append(fields, "ResultWriter")
	}

	if state.ToleratedFailurePercentage != nil {
		fields = append(fields, "ToleratedFailurePercentage")
	}

	if state.ToleratedFailureCount != nil {
		fields = append(fields, "ToleratedFailureCount")
	}

	return fields
}

// resolveMapItems resolves a Map state's item list: from ItemReader (an S3
// dataset, Distributed mode only) if set, otherwise from ItemsPath against
// the state's own input.
func resolveMapItems(ctx context.Context, e *executionEngine, state *stateDefinition, input string) ([]json.RawMessage, error) {
	if len(state.ItemReader) > 0 {
		return readItemsFromS3(ctx, e, state.ItemReader, input)
	}

	return resolveItemsPath(state.ItemsPath, input, contextObjectFrom(ctx))
}

// resolveItemsPath resolves a Map state's ItemsPath (default "$") against
// its raw JSON input and requires the result to be a JSON array.
func resolveItemsPath(path, input string, object map[string]any) ([]json.RawMessage, error) {
	if path == "" {
		path = "$"
	}

	var data any
	if err := decodeJSON([]byte(input), &data); err != nil {
		return nil, fmt.Errorf("parse input: %w", err)
	}

	value, err := resolveAnyJSONPath(path, pathScope{data: data, object: object})
	if err != nil {
		return nil, fmt.Errorf("resolve ItemsPath %q: %w", path, err)
	}

	items, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("itemsPath %q did not resolve to an array", path)
	}

	return marshalItems(items)
}

// marshalItems re-encodes each already-decoded item as its own JSON text.
func marshalItems(items []any) ([]json.RawMessage, error) {
	raw := make([]json.RawMessage, len(items))

	for i, item := range items {
		encoded, err := json.Marshal(item)
		if err != nil {
			return nil, fmt.Errorf("marshal item %d: %w", i, err)
		}

		raw[i] = encoded
	}

	return raw, nil
}
