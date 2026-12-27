package sessions

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

func failure(code coreapi.ErrorCode, message, details string) *coreapi.Error {
	return &coreapi.Error{Code: code, Message: message, Details: details}
}

func ioError(message string, err error) error {
	code := coreapi.CodeUnknown
	if errors.Is(err, fs.ErrPermission) {
		code = coreapi.CodePermissionDenied
	}
	return failure(code, message, err.Error())
}

const (
	readCache  = "Could not read the agent session cache"
	writeCache = "Could not write the agent session cache"
)

// dbError names what failed. SQLite's own message can quote a value, so only its result code is
// kept. Failures that are not SQLite's, and the end of the context, stay as they are.
func dbError(message string, err error) error {
	var refused *coreapi.Error
	if err == nil || errors.As(err, &refused) || errors.Is(err, errSuperseded) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	details := "SQLite access failed"
	if code := sqliteCode(err); code != 0 {
		if code&0xff == sqlite3.SQLITE_INTERRUPT {
			return context.Canceled
		}
		details = fmt.Sprintf("SQLite result code %d", code)
	}
	return failure(coreapi.CodeUnknown, message, details)
}

func sqliteCode(err error) int {
	var failed *sqlite.Error
	if errors.As(err, &failed) {
		return failed.Code()
	}
	return 0
}

// errSuperseded means another writer committed first. What it stored holds for the next sync.
var errSuperseded = errors.New("another sync has read this file")

// abortError ends a whole sync, while any other failure is of one file.
type abortError struct{ error }

func (e abortError) Unwrap() error { return e.error }

func aborted(err error) error {
	if err == nil || errors.Is(err, errSuperseded) {
		return err
	}
	return abortError{err}
}

func codeOf(err error) coreapi.ErrorCode {
	var failed *coreapi.Error
	if errors.As(err, &failed) {
		return failed.Code
	}
	return coreapi.CodeUnknown
}
