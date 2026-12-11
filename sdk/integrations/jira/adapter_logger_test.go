package jira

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
		Enabled:      true,
		BaseURL:      "https://example.atlassian.net",
		Username:     testutil.FakeJiraUsername,
		APIToken:     testutil.FakeJiraAPIToken,
		Platform:     PlatformCloud,
		TriggerLabel: "pilot",
		Polling:      &PollingConfig{Enabled: true},
	}

	poller := New(cfg).NewPoller(core.PollerDeps{
		Handler: core.IssueHandlerFunc(func(_ context.Context, _ core.IssueEvent) (*core.IssueResult, error) {
			return nil, nil
		}),
		Logger: logger,
	})
	p, ok := poller.(*Poller)
	if !ok {
		t.Fatalf("NewPoller returned %T, want *Poller", poller)
	}
	return []*Poller{p}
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
