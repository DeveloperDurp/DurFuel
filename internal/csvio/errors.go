package csvio

// FileError identifies a file-level CSV failure.
type FileError struct {
	Err  error
	Code string
}

func (e *FileError) Error() string { return e.Code }
func (e *FileError) Unwrap() error { return e.Err }

func rowError(row int, field, code string, err error) error {
	return &RowError{Row: row, Field: field, Code: code, Err: err}
}

func fileError(code string, err error) error { return &FileError{Code: code, Err: err} }

func parseError(row int, field string, err error) error {
	return rowError(row, field, "invalid_value", err)
}

func limitError(row int, field string) error {
	if row == 0 {
		return fileError("file_limit_exceeded", nil)
	}
	return rowError(row, field, "limit_exceeded", nil)
}
