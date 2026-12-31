package character_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

type fakeLoader struct {
	cfg config.Config
	err error
}

func (f fakeLoader) Load() (config.Config, error) { return f.cfg, f.err }

func TestKnown_ReportsLoggedInCharacters(t *testing.T) {
	store := fakeLoader{cfg: config.Config{Characters: []config.Character{{ID: 7, Name: "Seven"}}}}

	got, err := character.Known(store, 7)
	if err != nil || !got {
		t.Fatalf("Known(7) = %v, %v; want true, nil", got, err)
	}
	got, err = character.Known(store, 8)
	if err != nil || got {
		t.Fatalf("Known(8) = %v, %v; want false, nil", got, err)
	}
}

func TestKnown_WrapsLoadError(t *testing.T) {
	boom := errors.New("disk on fire")

	got, err := character.Known(fakeLoader{err: boom}, 7)
	if got {
		t.Error("Known reported true on a load error")
	}
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want it to wrap %v", err, boom)
	}
	if !strings.Contains(err.Error(), "load config") {
		t.Errorf("err = %q, want it to name \"load config\"", err)
	}
}

func TestErrNotFound_Message(t *testing.T) {
	if got := character.ErrNotFound.Error(); got != "character not found" {
		t.Errorf("ErrNotFound.Error() = %q, want %q", got, "character not found")
	}
}

func TestOpen_UnknownCharacterIsNotFoundAndOpensNothing(t *testing.T) {
	store := fakeLoader{cfg: config.Config{Characters: []config.Character{{ID: 7}}}}
	opened := false
	open := func(context.Context, int32) (string, error) {
		opened = true
		return "client", nil
	}

	got, err := character.Open(context.Background(), store, open, 8, "list thing")
	if !errors.Is(err, character.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if want := "list thing for character 8: character not found"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
	if opened || got != "" {
		t.Errorf("opened = %v, got = %q; want nothing opened", opened, got)
	}
}

func TestOpen_OpensTheAskedForCharacter(t *testing.T) {
	store := fakeLoader{cfg: config.Config{Characters: []config.Character{{ID: 7}}}}
	var asked int32
	open := func(_ context.Context, id int32) (string, error) {
		asked = id
		return "client", nil
	}

	got, err := character.Open(context.Background(), store, open, 7, "list thing")
	if err != nil || got != "client" || asked != 7 {
		t.Fatalf("Open = %q, %v (asked %d); want client, nil, 7", got, err, asked)
	}
}

func TestOpen_WrapsOpenerError(t *testing.T) {
	store := fakeLoader{cfg: config.Config{Characters: []config.Character{{ID: 7}}}}
	boom := errors.New("token revoked")
	open := func(context.Context, int32) (string, error) { return "", boom }

	_, err := character.Open(context.Background(), store, open, 7, "list thing")
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want it to wrap %v", err, boom)
	}
	if want := "list thing: token revoked"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestOpen_PassesLoadErrorUp(t *testing.T) {
	boom := errors.New("disk on fire")
	open := func(context.Context, int32) (string, error) { return "client", nil }

	_, err := character.Open(context.Background(), fakeLoader{err: boom}, open, 7, "list thing")
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "load config") {
		t.Fatalf("err = %v, want a wrapped load config error", err)
	}
}
