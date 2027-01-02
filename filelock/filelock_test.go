package filelock_test

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/rusher2004/new-eden-agent-toolkit/filelock"
)

const helperEnv = "FILELOCK_HELPER"

// TestHelperHold is not a test: it is the body of the helper process that
// TestLockSurvivesHolderDeath starts. It does nothing unless helperEnv is set.
func TestHelperHold(t *testing.T) {
	path := os.Getenv(helperEnv)
	if path == "" {
		return
	}
	if _, err := filelock.Acquire(context.Background(), path, 5*time.Second); err != nil {
		t.Fatalf("helper acquire: %v", err)
	}
	if _, err := os.Stdout.WriteString("held\n"); err != nil {
		t.Fatalf("helper write: %v", err)
	}
	time.Sleep(time.Minute)
}

// waitKilled reaps a helper that was killed, where a non-zero exit is expected.
func waitKilled(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	var exitErr *exec.ExitError
	if err := cmd.Wait(); err != nil && !errors.As(err, &exitErr) {
		t.Errorf("wait helper: %v", err)
	}
}

func TestAcquireExcludesSecondHolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	release, err := filelock.Acquire(context.Background(), path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := filelock.Acquire(context.Background(), path, 100*time.Millisecond); !errors.Is(err, filelock.ErrTimeout) {
		t.Fatalf("second acquire error = %v, want ErrTimeout", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	release2, err := filelock.Acquire(context.Background(), path, time.Second)
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	if err := release2(); err != nil {
		t.Fatal(err)
	}
}

func TestAcquireCreatesParentDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b", "x.lock")
	release, err := filelock.Acquire(context.Background(), path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("lock file missing: %v", err)
	}
}

func TestAcquireHonorsContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	release, err := filelock.Acquire(context.Background(), path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := release(); err != nil {
			t.Error(err)
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	_, err = filelock.Acquire(ctx, path, 10*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if errors.Is(err, filelock.ErrTimeout) {
		t.Fatalf("cancellation reported as timeout: %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v, want prompt return", d)
	}
}

func TestLockSurvivesHolderDeath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperHold$")
	cmd.Env = append(os.Environ(), helperEnv+"="+path)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	killed := false
	t.Cleanup(func() {
		if !killed {
			if err := cmd.Process.Kill(); err != nil {
				t.Errorf("kill helper: %v", err)
			}
			waitKilled(t, cmd)
		}
	})

	held := make(chan error, 1)
	go func() {
		line, err := bufio.NewReader(out).ReadString('\n')
		if err == nil && line != "held\n" {
			err = errors.New("unexpected helper output: " + line)
		}
		held <- err
	}()
	select {
	case err := <-held:
		if err != nil {
			t.Fatalf("helper: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("helper never reported held")
	}

	if _, err := filelock.Acquire(context.Background(), path, 200*time.Millisecond); !errors.Is(err, filelock.ErrTimeout) {
		t.Fatalf("acquire while helper holds = %v, want ErrTimeout", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	killed = true
	waitKilled(t, cmd)

	release, err := filelock.Acquire(context.Background(), path, 5*time.Second)
	if err != nil {
		t.Fatalf("acquire after holder death: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}
