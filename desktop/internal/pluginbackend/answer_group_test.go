package pluginbackend

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestAnswerGroupRequestCancellationScope(t *testing.T) {
	failure := errors.New("reply failed")
	for _, tc := range []struct {
		name   string
		cancel bool
		reply  error
		want   error
	}{
		{"request cancelled", true, context.Canceled, nil},
		{"wrapped cancellation", true, fmt.Errorf("read: %w", context.Canceled), nil},
		{"independent failure", true, failure, failure},
		{"unexpected cancellation", false, context.Canceled, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newAnswerGroup(t.Context())
			ready := make(chan struct{})
			g.start("read", func(ctx context.Context) error {
				select {
				case <-ready:
				case <-time.After(3 * time.Second):
					return errors.New("test did not release read")
				}
				if tc.cancel && ctx.Err() != context.Canceled {
					return errors.New("request was not cancelled")
				}
				return tc.reply
			})
			if tc.cancel {
				g.cancel("read")
			}
			close(ready)
			g.wait()
			if got := g.failure(); !errors.Is(got, tc.want) {
				t.Fatalf("session failure = %v; want %v", got, tc.want)
			}
		})
	}
}
