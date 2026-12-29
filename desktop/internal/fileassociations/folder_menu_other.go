//go:build !windows

package fileassociations

import "context"

func (*Manager) SetFolderMenu(context.Context, State, bool, string) (State, error) {
	return State{}, ErrUnsupported
}
