package dynamodb

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/klauspost/compress/zstd"
)

const defaultCSVDelimiter = ','

// streamError marks a failure of the object being read as a whole, as opposed
// to a malformed record that the rest of the object can survive.
type streamError struct{ err error }

func (e *streamError) Error() string { return e.err.Error() }

func (e *streamError) Unwrap() error { return e.err }

// recordHandler receives each record of an object: the item, or the reason
// the record is not one.
type recordHandler func(item Item, err error)

// openCompressed wraps an object's body in the decompressor its
// InputCompressionType names.
func openCompressed(compression string, body []byte) (io.ReadCloser, error) {
	switch compression {
	case compressionGzip:
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("failed to read gzip data: %w", err)
		}

		return zr, nil
	case compressionZstd:
		zr, err := zstd.NewReader(bytes.NewReader(body), zstd.WithDecoderConcurrency(1))
		if err != nil {
			return nil, fmt.Errorf("failed to read zstd data: %w", err)
		}

		return zr.IOReadCloser(), nil
	default:
		return io.NopCloser(bytes.NewReader(body)), nil
	}
}

// readImportRecords reads every record of one decompressed object in the
// import's format.
func readImportRecords(format string, options *InputFormatOptions, attrTypes map[string]string, r io.Reader, handle recordHandler) {
	switch format {
	case inputFormatCSV:
		readCSVRecords(options, attrTypes, r, handle)
	case inputFormatIon:
		readLineRecords(r, parseIonItem, handle)
	default:
		readLineRecords(r, parseDynamoDBJSONItem, handle)
	}
}

// readLineRecords reads newline-delimited records, which is how both the
// DYNAMODB_JSON and ION formats separate items.
func readLineRecords(r io.Reader, parse func([]byte) (Item, error), handle recordHandler) {
	br := bufio.NewReader(r)

	for {
		line, err := br.ReadBytes('\n')

		if len(bytes.TrimSpace(line)) > 0 {
			item, parseErr := parse(line)
			handle(item, parseErr)
		}

		if err != nil {
			if !errors.Is(err, io.EOF) {
				handle(nil, &streamError{err: err})
			}

			return
		}
	}
}

// parseDynamoDBJSONItem reads one line of a DYNAMODB_JSON export, {"Item":{...}}.
func parseDynamoDBJSONItem(line []byte) (Item, error) {
	var wrapped map[string]Item

	if err := json.Unmarshal(line, &wrapped); err != nil {
		return nil, fmt.Errorf("invalid DYNAMODB_JSON record: %w", err)
	}

	item := wrapped[ionItemField]
	if item == nil {
		return nil, errors.New("the record has no Item")
	}

	if repeatsNumberInSet(line) {
		return nil, fmt.Errorf("item refused: %w", &TableError{Code: errCodeValidation, Message: msgRepeatedNumber})
	}

	if fault := itemFaults(item).text(); fault != "" {
		return nil, fmt.Errorf("item refused: %w", &TableError{Code: errCodeValidation, Message: fault})
	}

	return item, nil
}

// readCSVRecords reads CSV records. The first line is the header unless the
// request lists the headers itself.
func readCSVRecords(options *InputFormatOptions, attrTypes map[string]string, r io.Reader, handle recordHandler) {
	cr := csv.NewReader(r)
	cr.Comma = defaultCSVDelimiter
	cr.FieldsPerRecord = -1

	var header []string

	if options != nil && options.Csv != nil {
		if options.Csv.Delimiter != "" {
			cr.Comma, _ = utf8.DecodeRuneInString(options.Csv.Delimiter)
		}

		header = options.Csv.HeaderList
	}

	if header == nil {
		first, err := cr.Read()
		if errors.Is(err, io.EOF) {
			return
		}

		if err != nil {
			handle(nil, &streamError{err: err})

			return
		}

		header = first
	}

	for {
		record, err := cr.Read()

		var parseErr *csv.ParseError

		switch {
		case errors.Is(err, io.EOF):
			return
		case errors.As(err, &parseErr):
			handle(nil, err)
		case err != nil:
			handle(nil, &streamError{err: err})

			return
		default:
			handle(csvItem(header, record, attrTypes))
		}
	}
}

// csvItem builds an item from a CSV record. Every column is a string except
// the ones the table's attribute definitions type, which are the key
// attributes of the table and its indexes.
func csvItem(header, record []string, attrTypes map[string]string) (Item, error) {
	if len(record) != len(header) {
		return nil, fmt.Errorf("the record has %d columns, the header has %d", len(record), len(header))
	}

	item := make(Item, len(record))

	for i, value := range record {
		if value == "" {
			continue
		}

		av, err := csvValue(attrTypes[header[i]], value)
		if err != nil {
			return nil, fmt.Errorf("column %q: %w", header[i], err)
		}

		item[header[i]] = av
	}

	return item, nil
}

func csvValue(attrType, value string) (AttributeValue, error) {
	switch attrType {
	case "N":
		r, ok := parseNumber(strings.TrimSpace(value))
		if !ok {
			return AttributeValue{}, fmt.Errorf("%q is not a DynamoDB number", value)
		}

		n := formatNumber(r)

		return AttributeValue{N: &n}, nil
	case "B":
		decoded, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			return AttributeValue{}, fmt.Errorf("%q is not base64: %w", value, err)
		}

		return AttributeValue{B: decoded}, nil
	default:
		return AttributeValue{S: &value}, nil
	}
}

// validateImportedItem checks an item against the key schema of the table and
// the types its attribute definitions give.
func validateImportedItem(table *Table, item Item) error {
	if len(item) == 0 {
		return errors.New("the item has no attributes")
	}

	for name := range item {
		av := item[name]
		if countAttributeValueTypes(&av) != 1 {
			return fmt.Errorf("attribute %q must have exactly one type", name)
		}
	}

	attrTypes := keyAttributeTypes(table)

	for _, ks := range table.KeySchema {
		av, ok := item[ks.AttributeName]
		if !ok {
			return fmt.Errorf("one or more parameter values were invalid: Missing the key %s in the item", ks.AttributeName)
		}

		// A CSV or Ion object can hold such a string. Saving it as JSON would
		// replace the invalid bytes and so change the item's primary key.
		if av.S != nil && !utf8.ValidString(*av.S) {
			return fmt.Errorf("one or more parameter values were invalid: the key %s is not valid UTF-8", ks.AttributeName)
		}
	}

	for name, attrType := range attrTypes {
		if av, ok := item[name]; ok && !matchesKeyAttributeType(av, attrType) {
			return fmt.Errorf("one or more parameter values were invalid: Type mismatch for key %s expected: %s", name, attrType)
		}
	}

	// The key and index key values may not be empty either.
	return validateItemKey(table, item)
}

// countAttributeValueTypes counts how many type descriptors an attribute
// value sets; a valid one sets exactly one.
func countAttributeValueTypes(av *AttributeValue) int {
	count := 0

	for _, set := range []bool{
		av.S != nil, av.N != nil, av.B != nil, av.SS != nil, av.NS != nil,
		av.BS != nil, av.M != nil, av.L != nil, av.NULL != nil, av.BOOL != nil,
	} {
		if set {
			count++
		}
	}

	return count
}
