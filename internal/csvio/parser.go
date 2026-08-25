package csvio

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Parse streams validated records to sink without retaining the input file.
func Parse(ctx context.Context, source io.Reader, options Options, sink Sink) (Report, error) {
	if sink == nil {
		return Report{}, fileError("nil_sink", nil)
	}
	limits := boundedLimits(options.Limits)
	limited := &boundedReader{source: source, limit: limits.MaxFileBytes}
	input, err := withoutBOM(limited)
	if err != nil {
		return Report{}, err
	}
	reader := csv.NewReader(input)
	reader.FieldsPerRecord = -1
	reader.ReuseRecord = true
	reader.LazyQuotes = false
	header, headerErr := reader.Read()
	if limited.count > limits.MaxFileBytes {
		return Report{}, limitError(0, "")
	}
	if headerErr != nil {
		return Report{}, fileError("missing_headers", headerErr)
	}
	if headerValidationErr := validateHeader(header); headerValidationErr != nil {
		return Report{}, headerValidationErr
	}
	indexes := indexHeader(header)
	return parseRows(ctx, reader, limited, limits, indexes, sink)
}

func boundedLimits(requested Limits) Limits {
	limits := hardLimits()
	if requested.MaxFileBytes > 0 && requested.MaxFileBytes < limits.MaxFileBytes {
		limits.MaxFileBytes = requested.MaxFileBytes
	}
	if requested.MaxRowBytes > 0 && requested.MaxRowBytes < limits.MaxRowBytes {
		limits.MaxRowBytes = requested.MaxRowBytes
	}
	if requested.MaxFieldBytes > 0 && requested.MaxFieldBytes < limits.MaxFieldBytes {
		limits.MaxFieldBytes = requested.MaxFieldBytes
	}
	if requested.MaxRows > 0 && requested.MaxRows < limits.MaxRows {
		limits.MaxRows = requested.MaxRows
	}
	return limits
}

//nolint:gocognit,gocyclo // the branches are the bounded reader state machine.
func parseRows(
	ctx context.Context, reader *csv.Reader, limited *boundedReader,
	limits Limits, indexes map[string]int, sink Sink,
) (Report, error) {
	var report Report
	previousOffset := reader.InputOffset()
	seen := make(map[string]int)
	for {
		if contextErr := ctx.Err(); contextErr != nil {
			return report, fmt.Errorf("parse csv: %w", contextErr)
		}
		row, readErr := reader.Read()
		if readErr == io.EOF {
			if limited.count > limits.MaxFileBytes {
				return report, limitError(0, "")
			}
			return report, nil
		}
		rowNumber := report.Rows + 2
		if limited.count > limits.MaxFileBytes {
			return report, limitError(rowNumber, "")
		}
		if readErr != nil {
			return report, rowError(rowNumber, "", "malformed_csv", readErr)
		}
		if report.Rows >= limits.MaxRows {
			return report, limitError(rowNumber, "")
		}
		currentOffset := reader.InputOffset()
		if currentOffset-previousOffset > limits.MaxRowBytes {
			return report, limitError(rowNumber, "")
		}
		previousOffset = currentOffset
		if len(row) != len(columns) {
			return report, rowError(rowNumber, "", "wrong_column_count", nil)
		}
		for field, value := range row {
			if !utf8.ValidString(value) {
				return report, rowError(rowNumber, columns[field], "invalid_utf8", nil)
			}
			if len(value) > limits.MaxFieldBytes {
				return report, limitError(rowNumber, columns[field])
			}
		}
		record, mapErr := mapRow(rowNumber, row, indexes)
		if mapErr != nil {
			return report, mapErr
		}
		fingerprint := fingerprintOf(record)
		if prior, ok := seen[fingerprint]; ok {
			report.Advisories = append(report.Advisories, Advisory{
				Row: rowNumber, Fingerprint: fingerprint,
				Message: fmt.Sprintf("duplicate of row %d", prior),
			})
		} else {
			seen[fingerprint] = rowNumber
		}
		if sinkErr := sink(record); sinkErr != nil {
			return report, fmt.Errorf("consume csv row %d: %w", rowNumber, sinkErr)
		}
		report.Rows++
	}
}

func withoutBOM(reader io.Reader) (io.Reader, error) {
	buffer := bufio.NewReader(reader)
	prefix, err := buffer.Peek(3)
	if err != nil && err != io.EOF {
		return nil, fileError("read_header", err)
	}
	if len(prefix) == 3 && string(prefix) == "\ufeff" {
		_, err = buffer.Discard(3)
		if err != nil {
			return nil, fileError("read_header", err)
		}
	}
	return buffer, nil
}

func validateHeader(header []string) error {
	if len(header) != len(columns) {
		return fileError("missing_headers", nil)
	}
	for index, expected := range columns {
		if header[index] != expected {
			return fileError("missing_headers", fmt.Errorf("column %q at position %d", expected, index+1))
		}
	}
	return nil
}

func indexHeader(header []string) map[string]int {
	indexes := make(map[string]int, len(header))
	for index, name := range header {
		indexes[name] = index
	}
	return indexes
}

type boundedReader struct {
	source io.Reader
	limit  int64
	count  int64
}

func (r *boundedReader) Read(buffer []byte) (int, error) {
	if r.count > r.limit {
		return 0, io.EOF
	}
	remaining := r.limit + 1 - r.count
	if int64(len(buffer)) > remaining {
		buffer = buffer[:remaining]
	}
	read, err := r.source.Read(buffer)
	r.count += int64(read)
	return read, err
}

func fingerprintOf(record Record) string {
	value := strings.Join([]string{
		record.VehicleID.String(), record.Occurrence.Time().Format(time.RFC3339Nano),
		record.Status.String(), volumeValue(record.Volume), record.Station.String(),
	}, "\x00")
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
}

func parseInt(row int, field, raw string) (int, error) {
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, parseError(row, field, err)
	}
	return value, nil
}
