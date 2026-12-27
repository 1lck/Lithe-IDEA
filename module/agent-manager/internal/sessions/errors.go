package sessions

import (
	"errors"
	"io/fs"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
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
