package config

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// Windows refuses to replace a file another process has open for reading
// (Go opens files without FILE_SHARE_DELETE), and for a moment refuses to
// open a file that is being replaced. Readers take no lock, so both happen
// when one neat loads while another saves, and both pass within
// milliseconds.
const (
	sharingRetryFor  = 2 * time.Second
	sharingRetryStep = 20 * time.Millisecond

	errSharingViolation = syscall.Errno(32) // ERROR_SHARING_VIOLATION
)

// rename moves oldPath over newPath, retrying while Windows refuses because
// another process is using newPath.
func rename(oldPath, newPath string) error {
	return retrySharing(func() error { return os.Rename(oldPath, newPath) })
}

// readShared reads path, retrying while Windows refuses because another
// process is replacing it.
func readShared(path string) (data []byte, err error) {
	err = retrySharing(func() error {
		data, err = os.ReadFile(path)
		return err
	})
	return data, err
}

// retrySharing runs f until it returns anything but a sharing or access
// error, or sharingRetryFor passes, and returns its last error.
func retrySharing(f func() error) error {
	deadline := time.Now().Add(sharingRetryFor)
	for {
		err := f()
		if err == nil || !(errors.Is(err, errSharingViolation) || errors.Is(err, syscall.ERROR_ACCESS_DENIED)) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(sharingRetryStep)
	}
}
