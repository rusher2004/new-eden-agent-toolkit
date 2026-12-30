//go:build unix

package cli_test

import (
	"context"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

func TestBuild_SignalCancelsOperation(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			cleaned := false
			op := operation.New(demoName, demoDescription, operation.Read,
				func(ctx context.Context, _ demoIn) (demoOut, error) {
					defer func() { cleaned = true }()
					if err := syscall.Kill(os.Getpid(), sig); err != nil {
						return demoOut{}, err
					}
					select {
					case <-ctx.Done():
						return demoOut{}, ctx.Err()
					case <-time.After(5 * time.Second):
						t.Error("the signal did not cancel the operation")
						return demoOut{}, nil
					}
				})
			res := run(t, build(t, op), "", "demo", "lookup", "--character", "7")
			if !cleaned {
				t.Error("the operation's cleanup did not run")
			}
			if res.code != 1 {
				t.Errorf("exit %d, want 1", res.code)
			}
			if msg := errorLine(t, res.stderr); !strings.Contains(msg, "canceled") {
				t.Errorf("error = %q, want a cancellation", msg)
			}
		})
	}
}
