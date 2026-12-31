// Package server answers questions about EVE Online's servers and about ESI
// itself: whether the game is up and how many pilots are online, ESI's route
// health, its changelog, its names and its compatibility dates. All of it is
// public data, so no operation needs a logged-in character. Its operations
// are exposed by the MCP server and the CLI through operation.Operation.
package server

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// publicESI is the public ESI calls Service makes.
type publicESI interface {
	Status(ctx context.Context) (*esiapi.Status, error)
	MetaChangelog(ctx context.Context) (*esiapi.MetaChangelog, error)
	MetaCompatibilityDates(ctx context.Context) (*esiapi.MetaCompatibilityDates, error)
	MetaName(ctx context.Context) (*esiapi.MetaName, error)
	MetaStatus(ctx context.Context) (*esiapi.MetaStatus, error)
}

// Service holds the server operations.
type Service struct {
	openPublic func() publicESI
}

// New returns a Service. openPublic builds a public ESI client. It is generic
// so callers outside the package can pass a concrete value without naming the
// unexported interface.
func New[P publicESI](openPublic func() P) *Service {
	return &Service{openPublic: func() publicESI { return openPublic() }}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("get_status",
			"Get the current EVE Online server status: player count, version, start time, and VIP mode (public data, no character required).",
			operation.Read, s.Status),
		operation.New("get_esi_changelog",
			"Get ESI's own changelog, keyed by date (public data, no character required).",
			operation.Read, s.EsiChangelog),
		operation.New("list_esi_compatibility_dates",
			"List every compatibility date ESI currently accepts (public data, no character required).",
			operation.Read, s.EsiCompatibilityDates),
		operation.New("get_esi_name",
			"Get ESI's current and historical names (public data, no character required).",
			operation.Read, s.EsiName),
		operation.New("get_esi_status",
			"Get the health status of every ESI route (public data, no character required).",
			operation.Read, s.EsiStatus),
	}
}

// --- get_status (public) ---

type StatusInput struct{}
type GetStatusOutput struct {
	Players       int64     `json:"players"`
	ServerVersion string    `json:"serverVersion"`
	StartTime     time.Time `json:"startTime"`
	Vip           bool      `json:"vip"`
}

// Status returns the game server's player count, version, start time and VIP
// mode.
func (s *Service) Status(ctx context.Context, _ StatusInput) (GetStatusOutput, error) {
	status, err := s.openPublic().Status(ctx)
	if err != nil {
		return GetStatusOutput{}, fmt.Errorf("get status: %w", err)
	}
	return GetStatusOutput{Players: status.Players, ServerVersion: status.ServerVersion, StartTime: status.StartTime, Vip: status.Vip}, nil
}

// --- get_esi_changelog (public) ---

type ChangelogEntry struct {
	CompatibilityDate string `json:"compatibilityDate"`
	Description       string `json:"description"`
	Method            string `json:"method"`
	Path              string `json:"path"`
	Type              string `json:"type"`
}

type EsiChangelogInput struct{}
type EsiChangelogOutput struct {
	Changelog map[string][]ChangelogEntry `json:"changelog"`
}

// EsiChangelog returns ESI's changelog keyed by date.
func (s *Service) EsiChangelog(ctx context.Context, _ EsiChangelogInput) (EsiChangelogOutput, error) {
	changelog, err := s.openPublic().MetaChangelog(ctx)
	if err != nil {
		return EsiChangelogOutput{}, fmt.Errorf("get esi changelog: %w", err)
	}
	out := make(map[string][]ChangelogEntry, len(changelog.Changelog))
	for date, entries := range changelog.Changelog {
		converted := make([]ChangelogEntry, len(entries))
		for i, e := range entries {
			converted[i] = ChangelogEntry{
				CompatibilityDate: e.CompatibilityDate, Description: e.Description,
				Method: e.Method, Path: e.Path, Type: e.Type,
			}
		}
		out[date] = converted
	}
	return EsiChangelogOutput{Changelog: out}, nil
}

// --- list_esi_compatibility_dates (public, no input) ---

type EsiCompatibilityDatesInput struct{}
type EsiCompatibilityDatesOutput struct {
	CompatibilityDates []string `json:"compatibilityDates"`
}

// EsiCompatibilityDates lists every compatibility date ESI accepts.
func (s *Service) EsiCompatibilityDates(ctx context.Context, _ EsiCompatibilityDatesInput) (EsiCompatibilityDatesOutput, error) {
	dates, err := s.openPublic().MetaCompatibilityDates(ctx)
	if err != nil {
		return EsiCompatibilityDatesOutput{}, fmt.Errorf("list esi compatibility dates: %w", err)
	}
	return EsiCompatibilityDatesOutput{CompatibilityDates: dates.CompatibilityDates}, nil
}

// --- get_esi_name (public, no input) ---

type NameEntry struct {
	Date string `json:"date"`
	Name string `json:"name"`
}

type EsiNameInput struct{}
type EsiNameOutput struct {
	Current string      `json:"current"`
	History []NameEntry `json:"history"`
}

// EsiName returns ESI's current and past names.
func (s *Service) EsiName(ctx context.Context, _ EsiNameInput) (EsiNameOutput, error) {
	name, err := s.openPublic().MetaName(ctx)
	if err != nil {
		return EsiNameOutput{}, fmt.Errorf("get esi name: %w", err)
	}
	history := make([]NameEntry, len(name.History))
	for i, h := range name.History {
		history[i] = NameEntry{Date: h.Date, Name: h.Name}
	}
	return EsiNameOutput{Current: name.Current, History: history}, nil
}

// --- get_esi_status (public, no input) ---

type RouteStatus struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Status string `json:"status"`
}

type EsiStatusInput struct{}
type EsiStatusOutput struct {
	Routes []RouteStatus `json:"routes"`
}

// EsiStatus returns the health of every ESI route.
func (s *Service) EsiStatus(ctx context.Context, _ EsiStatusInput) (EsiStatusOutput, error) {
	status, err := s.openPublic().MetaStatus(ctx)
	if err != nil {
		return EsiStatusOutput{}, fmt.Errorf("get esi status: %w", err)
	}
	out := make([]RouteStatus, len(status.Routes))
	for i, r := range status.Routes {
		out[i] = RouteStatus{Method: r.Method, Path: r.Path, Status: r.Status}
	}
	return EsiStatusOutput{Routes: out}, nil
}
