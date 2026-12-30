package cli_test

import (
	"bytes"
	"context"
	"errors"
	"log"
	"log/slog"
	"strings"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

func TestBuild_LogsKeepToStderrContract(t *testing.T) {
	op := operation.New(demoName, demoDescription, operation.Read,
		func(ctx context.Context, in demoIn) (demoOut, error) {
			slog.Default().DebugContext(ctx, "too quiet")
			slog.Default().InfoContext(ctx, "downloading", "size", "176 MB")
			slog.Default().With("dataset", "types").WithGroup("sync").WarnContext(ctx, "refresh failed", "error", errors.New("no route"))
			return demoOut{CharacterID: in.CharacterID, Types: []int64{}}, nil
		})

	var before bytes.Buffer
	oldOut := log.Writer()
	log.SetOutput(&before)
	t.Cleanup(func() { log.SetOutput(oldOut) })

	res := run(t, build(t, op), "", "demo", "lookup", "--character", "7")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
	}
	lines := strings.Split(strings.TrimRight(res.stderr, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("stderr = %q, want a progress line and a warning line", res.stderr)
	}
	if want := "downloading (size=176 MB)"; lines[0] != want {
		t.Errorf("progress = %q, want %q", lines[0], want)
	}
	if got, want := warningLine(t, lines[1]), "refresh failed (dataset=types, sync.error=no route)"; got != want {
		t.Errorf("warning = %q, want %q", got, want)
	}
	if before.Len() != 0 {
		t.Errorf("the previous logger got %q during the run", before.String())
	}

	slog.Default().Warn("after the run")
	if !strings.Contains(before.String(), "after the run") {
		t.Errorf("the previous logger was not restored: it got %q", before.String())
	}
}
