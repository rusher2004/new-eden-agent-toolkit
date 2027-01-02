// Package filelock is a cross-process advisory lock on a file, built on
// gofrs/flock so it works on Linux, macOS and Windows. The OS releases the
// lock when its holder dies. Lock files are never deleted: deleting one races
// with processes waiting on it.
package filelock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

// ErrTimeout is returned, wrapped with the lock path, when Acquire gives up
// waiting because its timeout passed.
var ErrTimeout = errors.New("timed out waiting for lock")

// retryInterval is how often a held lock is polled.
const retryInterval = 25 * time.Millisecond

// Acquire takes an exclusive lock on the file at path, creating the file
// (mode 0600) and its parent directory (mode 0700) if needed. It retries until
// ctx ends or timeout passes. A timeout returns an error wrapping ErrTimeout;
// a cancelled ctx returns an error wrapping ctx's error. The returned release
// unlocks and returns any unlock error. A process's own second Acquire on a
// path it holds does not get through.
func Acquire(ctx context.Context, path string, timeout time.Duration) (release func() error, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create directory for lock %s: %w", path, err)
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	l := flock.New(path, flock.SetFlag(os.O_CREATE|os.O_RDWR), flock.SetPermissions(0o600))
	locked, err := l.TryLockContext(tctx, retryInterval)
	if err != nil {
		// The parent context ending is a cancellation, not a timeout.
		if cerr := ctx.Err(); cerr != nil {
			return nil, fmt.Errorf("wait for lock %s: %w", path, cerr)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("wait for lock %s: %w", path, ErrTimeout)
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	if !locked {
		return nil, fmt.Errorf("wait for lock %s: %w", path, ErrTimeout)
	}
	return func() error {
		if err := l.Unlock(); err != nil {
			return fmt.Errorf("unlock %s: %w", path, err)
		}
		return nil
	}, nil
}
