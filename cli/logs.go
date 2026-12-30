package cli

import (
	"context"
	"log"
	"log/slog"
	"strings"
)

// routeLogs makes the default slog logger write through s while a leaf runs,
// so what the sources log (a failed SDE refresh, say) keeps to the stderr
// contract. The returned function puts the previous logger back.
func routeLogs(s *stderrLines) (restore func()) {
	logger, out, flags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(slog.New(logHandler{lines: s}))
	return func() {
		slog.SetDefault(logger)
		// SetDefault also redirected the log package, which slog's original
		// handler writes through, and doesn't undo that itself.
		log.SetOutput(out)
		log.SetFlags(flags)
	}
}

// logHandler writes a record as one line: a warning at slog.LevelWarn and
// above, progress at slog.LevelInfo. Attributes follow the message as
// "message (key=value, key=value)".
type logHandler struct {
	lines *stderrLines
	attrs []string // formatted by WithAttrs
	group string   // key prefix from WithGroup, with its trailing dot
}

func (h logHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelInfo
}

func (h logHandler) Handle(_ context.Context, r slog.Record) error {
	attrs := append([]string(nil), h.attrs...)
	r.Attrs(func(a slog.Attr) bool {
		attrs = append(attrs, h.group+a.String())
		return true
	})
	msg := r.Message
	if len(attrs) > 0 {
		msg += " (" + strings.Join(attrs, ", ") + ")"
	}
	if r.Level >= slog.LevelWarn {
		h.lines.warning(msg)
	} else {
		h.lines.progress(msg)
	}
	return nil
}

func (h logHandler) WithAttrs(as []slog.Attr) slog.Handler {
	attrs := append([]string(nil), h.attrs...)
	for _, a := range as {
		attrs = append(attrs, h.group+a.String())
	}
	h.attrs = attrs
	return h
}

func (h logHandler) WithGroup(name string) slog.Handler {
	if name != "" {
		h.group += name + "."
	}
	return h
}
