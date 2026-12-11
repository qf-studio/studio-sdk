package linear

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/qf-studio/studio-sdk/sdk/core"
	"github.com/qf-studio/studio-sdk/sdk/testutil"
)

// loggerBridgePollers builds the pollers of an enabled adapter with logger as
// PollerDeps.Logger.
func loggerBridgePollers(t *testing.T, logger *slog.Logger) []*Poller {
	t.Helper()
	cfg := &Config{
		Enabled: true,
		Workspaces: []*WorkspaceConfig{
			{Name: "one", APIKey: testutil.FakeLinearToken, TeamID: "TEAM1", TriggerLabel: "pilot"},
			{Name: "two", APIKey: testutil.FakeLinearToken, TeamID: "TEAM2", TriggerLabel: "pilot"},
		},
	}

	poller := New(cfg).NewPoller(core.PollerDeps{
		Handler: core.IssueHandlerFunc(func(_ context.Context, _ core.IssueEvent) (*core.IssueResult, error) {
			return nil, nil
		}),
		Logger: logger,
	})
	multi, ok := poller.(*multiPoller)
	if !ok {
		t.Fatalf("NewPoller returned %T, want *multiPoller", poller)
	}
	var out []*Poller
	for _, sub := range multi.pollers {
		p, ok := sub.(*Poller)
		if !ok {
			t.Fatalf("workspace poller is %T, want *Poller", sub)
		}
		out = append(out, p)
	}
	return out
}

// mutation pin: Adapter.NewPoller does not pass PollerDeps.Logger to the poller -> this test fails
func TestAdapter_NewPoller_BridgesLogger(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	for i, p := range loggerBridgePollers(t, logger) {
		if p.logger != logger {
			t.Errorf("poller %d: logger is not PollerDeps.Logger", i)
		}
	}
}

// A nil PollerDeps.Logger keeps the default logger of the poller (slog.Default()).
func TestAdapter_NewPoller_NilLoggerKeepsDefault(t *testing.T) {
	for i, p := range loggerBridgePollers(t, nil) {
		if p.logger == nil {
			t.Errorf("poller %d: logger is nil, want the default logger", i)
		}
	}
}
