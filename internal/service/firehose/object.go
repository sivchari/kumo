package firehose

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/firehose/types"
	"github.com/google/uuid"
	"github.com/klauspost/compress/snappy"
	"github.com/klauspost/compress/snappy/xerial"
)

// hadoopBlockBytes is the most data a block of Hadoop-compatible Snappy holds.
const hadoopBlockBytes = 256 << 10

// newObject returns the write of body as one object under the key prefix,
// compressed as the location asks. The name of the object carries the time at
// of its oldest record.
func newObject(plan *deliveryPlan, location *s3Location, prefix string, at time.Time, body []byte) *pendingWrite {
	compressed, extension, err := compress(location.compression, body)
	if err != nil {
		// Writing to memory does not fail.
		compressed, extension = body, ""
	}

	if location.extension != "" {
		extension = location.extension
	}

	return &pendingWrite{
		Bucket: location.bucket,
		Key: fmt.Sprintf("%s%s-%s-%s-%s%s", prefix, plan.stream, plan.version,
			at.Format("2006-01-02-15-04-05"), uuid.NewString(), extension),
		Body: compressed,
	}
}

// compress returns body in the format, and the extension of an object of it.
func compress(format types.CompressionFormat, body []byte) ([]byte, string, error) {
	var (
		buffer    bytes.Buffer
		writer    io.WriteCloser
		extension string
	)

	switch format {
	case types.CompressionFormatGzip:
		writer, extension = gzip.NewWriter(&buffer), ".gz"
	case types.CompressionFormatZip:
		archive := zip.NewWriter(&buffer)

		entry, err := archive.Create("data")
		if err != nil {
			return nil, "", fmt.Errorf("zip: %w", err)
		}

		if _, err := entry.Write(body); err != nil {
			return nil, "", fmt.Errorf("zip: %w", err)
		}

		if err := archive.Close(); err != nil {
			return nil, "", fmt.Errorf("zip: %w", err)
		}

		return buffer.Bytes(), ".zip", nil
	case types.CompressionFormatSnappy:
		// The framing of snappy-java, which Firehose is written in.
		return xerial.Encode(nil, body), ".snappy", nil
	case types.CompressionFormatHadoopSnappy:
		return hadoopSnappy(body), ".hsnappy", nil
	case types.CompressionFormatUncompressed:
		return body, "", nil
	default:
		return body, "", nil
	}

	if _, err := writer.Write(body); err != nil {
		return nil, "", fmt.Errorf("%s: %w", format, err)
	}

	if err := writer.Close(); err != nil {
		return nil, "", fmt.Errorf("%s: %w", format, err)
	}

	return buffer.Bytes(), extension, nil
}

// hadoopSnappy returns body as blocks of the Snappy codec of Hadoop: the length
// of the data, the length of its compressed form, and the compressed form.
func hadoopSnappy(body []byte) []byte {
	var out []byte

	for len(body) > 0 {
		block := body[:min(len(body), hadoopBlockBytes)]
		body = body[len(block):]
		compressed := snappy.Encode(nil, block)

		out = appendLength(appendLength(out, len(block)), len(compressed))
		out = append(out, compressed...)
	}

	return out
}

// appendLength appends the four bytes of the length of a block.
func appendLength(out []byte, length int) []byte {
	// A block is at most hadoopBlockBytes, and its compressed form little more.
	if length < 0 || length > math.MaxInt32 {
		length = 0
	}

	return binary.BigEndian.AppendUint32(out, uint32(length))
}

// errorLines returns the failed records as Firehose writes them to the error
// output: one JSON document per line.
func errorLines(failures []failedRecord, at time.Time) []byte {
	var lines bytes.Buffer

	encoder := json.NewEncoder(&lines)

	for _, failure := range failures {
		// A struct of strings, numbers and bytes always encodes.
		_ = encoder.Encode(errorDocument{
			AttemptsMade:           failure.attempts,
			ArrivalTimestamp:       failure.record.Received.UnixMilli(),
			ErrorCode:              failure.code,
			ErrorMessage:           failure.message,
			AttemptEndingTimestamp: at.UnixMilli(),
			RawData:                failure.record.Data,
			LambdaARN:              failure.lambdaARN,
		})
	}

	return lines.Bytes()
}
