package cli

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/app/singleinstance"
)

// The launcher only transports checked selectors. Receipts use a private,
// one-use instance address in the same user's namespace. No caller-chosen
// filesystem path, command line, environment or script crosses this boundary.
const themeRequest = "--lithe-theme-selection-v1"
const themeReceipt = "app.lithe.theme.receipt.v1\x00"

var ErrNoThemeOwner = errors.New("theme_owner_unavailable")

// SetTheme returns only after the application reports the outcome of saving.
// A transport acknowledgment by itself says only that the inbox took the request.
func SetTheme(ctx context.Context, instanceID string, command core.ThemeCommand) (core.ThemeEdit, error) {
	var result core.ThemeEdit
	nonce := rand.Text()
	received := make(chan string, 1)
	reply, primary, err := singleinstance.SingleInstance(themeReceipt+nonce, nil, func(launch singleinstance.Launch) {
		if len(launch.Args) == 1 {
			select {
			case received <- launch.Args[0]:
			default:
			}
		}
	})
	if err != nil {
		return result, err
	}
	if !primary {
		return result, ErrNoThemeOwner
	}
	defer reply.Close()
	if err := ctx.Err(); err != nil {
		return result, err
	}
	payload, err := json.Marshal(command)
	if err != nil {
		return result, err
	}
	claim, primary, err := singleinstance.SingleInstance(instanceID, []string{themeRequest, nonce, string(payload)}, func(singleinstance.Launch) {})
	if err != nil {
		return result, err
	}
	if primary {
		claim.Close()
		return result, ErrNoThemeOwner
	}
	select {
	case <-ctx.Done():
		return result, ctx.Err()
	case text := <-received:
		err := json.Unmarshal([]byte(text), &result)
		return result, err
	}
}

// ThemeSelection recognizes only a local, single-purpose handoff. The receiver
// asks Core to validate the selected slot against a fresh catalog under lock.
func ThemeSelection(args []string) (core.ThemeCommand, string, bool) {
	var cmd core.ThemeCommand
	if len(args) != 3 || args[0] != themeRequest || len(args[1]) < 26 || len(args[1]) > 64 || len(args[2]) > 2048 {
		return cmd, "", false
	}
	for _, ch := range args[1] {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", ch) {
			return cmd, "", false
		}
	}
	if err := json.Unmarshal([]byte(args[2]), &cmd); err != nil || cmd.Operation != "set" || cmd.ID == "" || len(cmd.ID) > 200 ||
		cmd.Path != "" || cmd.Key != "" || cmd.Value != "" || cmd.Name != "" || cmd.Seed != "" {
		return core.ThemeCommand{}, "", false
	}
	return cmd, args[1], true
}

func ReplyTheme(nonce string, result core.ThemeEdit) error {
	// Bound the reply and keep unrelated plugin variables out of the transport.
	if result.Theme != nil {
		slot := result.Theme
		result.Theme = &core.ThemeSlot{ID: slot.ID, Requested: slot.Requested, Name: slot.Name, Dark: slot.Dark, Valid: slot.Valid}
	}
	if len(result.Diagnostics) > 0 {
		first := result.Diagnostics[0]
		if len(first.Path) > 256 {
			first.Path = "$"
		}
		result.Diagnostics = []core.ThemeDiagnostic{first}
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return err
	}
	claim, primary, err := singleinstance.SingleInstance(themeReceipt+nonce, []string{string(payload)}, func(singleinstance.Launch) {})
	if err != nil {
		return err
	}
	if primary {
		claim.Close()
		return ErrNoThemeOwner
	}
	return nil
}
