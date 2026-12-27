package agents

import (
	"context"
	"encoding/json"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

// Handle answers one command of an Executor: it runs work with the payload and the result in its own
// types, or through JSON when the caller has others.
func Handle[Q, A any](ctx context.Context, payload, result any, work func(context.Context, Q) (A, error)) error {
	request, ok := payload.(Q)
	if !ok && ConvertJSON(payload, &request) != nil {
		return Refuse(coreapi.CodeInvalidRequest, "agents.invalidPayload", "Invalid agent command payload")
	}
	answer, err := work(ctx, request)
	if err != nil || result == nil {
		return err
	}
	if target, ok := result.(*A); ok {
		*target = answer
		return nil
	}
	return ConvertJSON(answer, result)
}

// Refuse is the refusal of a command; details is its stable name.
func Refuse(code coreapi.ErrorCode, details, message string) error {
	return &coreapi.Error{Code: code, Details: details, Message: message}
}

// ConvertJSON reads into to what from is in JSON.
func ConvertJSON(from, to any) error {
	data, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, to)
}
