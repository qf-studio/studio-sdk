package github

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/qf-studio/studio-sdk/sdk/core"
	"github.com/qf-studio/studio-sdk/sdk/testutil"
)

func newTestSyncClient(t *testing.T, handler http.HandlerFunc) *SyncClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := NewClientWithBaseURL(testutil.FakeGitHubToken, server.URL)
	return NewSyncClient(client, "owner", "repo")
}

func TestSyncClient_ImplementsSyncCapable(t *testing.T) {
	var _ core.SyncCapable = (*SyncClient)(nil)
}

// TestListUpdatedSince_MultiPage verifies exhaustive cursor pagination and
// that the since filter, sort, and direction params reach the API.
func TestSyncClient_ListUpdatedSince_MultiPage(t *testing.T) {
	page1 := make([]*Issue, issuesSyncPerPage)
	for i := range page1 {
		page1[i] = &Issue{Number: i + 1, Title: fmt.Sprintf("Issue %d", i+1), State: "open"}
	}
	page2 := []*Issue{
		{Number: 101, Title: "Issue 101", State: "closed"},
		{Number: 102, Title: "Issue 102", State: "open"},
	}

	var gotSince, gotSort, gotDirection []string
	calls := 0
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		q := r.URL.Query()
		gotSince = append(gotSince, q.Get("since"))
		gotSort = append(gotSort, q.Get("sort"))
		gotDirection = append(gotDirection, q.Get("direction"))
		if q.Get("per_page") != "100" {
			t.Errorf("per_page = %q, want 100", q.Get("per_page"))
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if q.Get("page") == "2" {
			_ = json.NewEncoder(w).Encode(page2)
		} else {
			_ = json.NewEncoder(w).Encode(page1)
		}
	})

	since := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	snaps1, cursor1, err := client.ListUpdatedSince(context.Background(), "", since, "")
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if len(snaps1) != issuesSyncPerPage {
		t.Fatalf("page 1: got %d snapshots, want %d", len(snaps1), issuesSyncPerPage)
	}
	if cursor1 == "" {
		t.Fatalf("page 1: expected non-empty next cursor")
	}

	snaps2, cursor2, err := client.ListUpdatedSince(context.Background(), "", since, cursor1)
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if len(snaps2) != 2 {
		t.Fatalf("page 2: got %d snapshots, want 2", len(snaps2))
	}
	if cursor2 != "" {
		t.Fatalf("page 2: expected empty (exhausted) cursor, got %q", cursor2)
	}

	if calls != 2 {
		t.Fatalf("expected 2 API calls, got %d", calls)
	}
	for _, v := range gotSince {
		if v != since.Format(time.RFC3339) {
			t.Errorf("since = %q, want %q", v, since.Format(time.RFC3339))
		}
	}
	for _, v := range gotSort {
		if v != "updated" {
			t.Errorf("sort = %q, want %q", v, "updated")
		}
	}
	for _, v := range gotDirection {
		if v != "asc" {
			t.Errorf("direction = %q, want %q", v, "asc")
		}
	}
}

// TestListUpdatedSince_FiltersPullRequests verifies that items carrying a
// pull_request key are excluded from the snapshot list, and that a page
// consisting only of PRs still correctly reports exhaustion via the raw
// batch length (not the post-filter count).
func TestSyncClient_ListUpdatedSince_FiltersPullRequests(t *testing.T) {
	batch := []*Issue{
		{Number: 1, Title: "Real issue"},
		{Number: 2, Title: "A PR", PullRequest: &struct{}{}},
		{Number: 3, Title: "Another real issue"},
	}

	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(batch)
	})

	snaps, cursor, err := client.ListUpdatedSince(context.Background(), "", time.Time{}, "")
	if err != nil {
		t.Fatalf("ListUpdatedSince() error = %v", err)
	}
	if len(snaps) != 2 {
		t.Fatalf("got %d snapshots, want 2 (PR excluded)", len(snaps))
	}
	for _, s := range snaps {
		if s.NativeID == "2" {
			t.Errorf("PR #2 should have been filtered out")
		}
	}
	if cursor != "" {
		t.Errorf("cursor = %q, want empty (batch < per_page)", cursor)
	}
}

func TestSyncClient_ListAll_ExhaustsPages(t *testing.T) {
	page1 := make([]*Issue, issuesSyncPerPage)
	for i := range page1 {
		page1[i] = &Issue{Number: i + 1}
	}
	page2 := []*Issue{{Number: 101}}

	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("since") != "" {
			t.Errorf("ListAll should not set since, got %q", q.Get("since"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if q.Get("page") == "2" {
			_ = json.NewEncoder(w).Encode(page2)
		} else {
			_ = json.NewEncoder(w).Encode(page1)
		}
	})

	var all []core.IssueSnapshot
	page := core.Cursor("")
	for {
		snaps, next, err := client.ListAll(context.Background(), "", page)
		if err != nil {
			t.Fatalf("ListAll() error = %v", err)
		}
		all = append(all, snaps...)
		if next == "" {
			break
		}
		page = next
	}

	if len(all) != issuesSyncPerPage+1 {
		t.Fatalf("got %d snapshots, want %d", len(all), issuesSyncPerPage+1)
	}
}

func TestSyncClient_GetIssue(t *testing.T) {
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/owner/repo/issues/42" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(&Issue{
			Number:  42,
			Title:   "Test issue",
			Body:    "body",
			State:   "open",
			Labels:  []Label{{Name: "priority:high"}},
			HTMLURL: "https://github.com/owner/repo/issues/42",
		})
	})

	snap, err := client.GetIssue(context.Background(), "42")
	if err != nil {
		t.Fatalf("GetIssue() error = %v", err)
	}
	if snap.NativeID != "42" {
		t.Errorf("NativeID = %q, want %q", snap.NativeID, "42")
	}
	if snap.SequenceID != "GH-42" {
		t.Errorf("SequenceID = %q, want %q", snap.SequenceID, "GH-42")
	}
	if snap.State != "open" || snap.StateGroup != "open" {
		t.Errorf("State/StateGroup = %q/%q, want open/open", snap.State, snap.StateGroup)
	}
	if snap.Priority != core.PriorityHigh {
		t.Errorf("Priority = %q, want %q", snap.Priority, core.PriorityHigh)
	}
}

// TestSyncClient_ListAll_ClosedAt verifies that the payload's closed_at
// reaches the snapshot for a closed issue and that null gives nil.
func TestSyncClient_ListAll_ClosedAt(t *testing.T) {
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`[
			{"number": 1, "state": "closed", "closed_at": "2026-03-04T05:06:07Z"},
			{"number": 2, "state": "open", "closed_at": null}
		]`))
	})

	snaps, _, err := client.ListAll(context.Background(), "", "")
	if err != nil {
		t.Fatalf("ListAll() error = %v", err)
	}
	if len(snaps) != 2 {
		t.Fatalf("got %d snapshots, want 2", len(snaps))
	}
	want := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	if snaps[0].ClosedAt == nil || !snaps[0].ClosedAt.Equal(want) {
		t.Errorf("closed issue ClosedAt = %v, want %v", snaps[0].ClosedAt, want)
	}
	if snaps[1].ClosedAt != nil {
		t.Errorf("open issue ClosedAt = %v, want nil", *snaps[1].ClosedAt)
	}
}

// TestSyncClient_GetIssue_ClosedAt verifies GetIssue carries closed_at onto
// the snapshot for a closed issue and leaves it nil for an open one.
func TestSyncClient_GetIssue_ClosedAt(t *testing.T) {
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if r.URL.Path == "/repos/owner/repo/issues/7" {
			_, _ = w.Write([]byte(`{"number": 7, "state": "closed", "closed_at": "2026-01-02T03:04:05Z"}`))
			return
		}
		_, _ = w.Write([]byte(`{"number": 8, "state": "open", "closed_at": null}`))
	})

	closed, err := client.GetIssue(context.Background(), "7")
	if err != nil {
		t.Fatalf("GetIssue(7) error = %v", err)
	}
	want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if closed.ClosedAt == nil || !closed.ClosedAt.Equal(want) {
		t.Errorf("closed issue ClosedAt = %v, want %v", closed.ClosedAt, want)
	}

	open, err := client.GetIssue(context.Background(), "8")
	if err != nil {
		t.Fatalf("GetIssue(8) error = %v", err)
	}
	if open.ClosedAt != nil {
		t.Errorf("open issue ClosedAt = %v, want nil", *open.ClosedAt)
	}
}

func TestSyncClient_GetIssue_RejectsPullRequest(t *testing.T) {
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(&Issue{Number: 7, PullRequest: &struct{}{}})
	})

	if _, err := client.GetIssue(context.Background(), "7"); err == nil {
		t.Fatal("expected error for nativeID referring to a pull request")
	}
}

func TestSyncClient_UpdateFields_PartialPatch(t *testing.T) {
	var gotBody map[string]interface{}
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Errorf("method = %s, want PATCH", r.Method)
		}
		if r.URL.Path != "/repos/owner/repo/issues/9" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(&Issue{Number: 9, Title: "Updated title", State: "open"})
	})

	snap, err := client.UpdateFields(context.Background(), "9", core.FieldPatch{
		"title": "Updated title",
	})
	if err != nil {
		t.Fatalf("UpdateFields() error = %v", err)
	}
	if _, hasBody := gotBody["body"]; hasBody {
		t.Errorf("partial patch should not send unset field %q", "body")
	}
	if _, hasLabels := gotBody["labels"]; hasLabels {
		t.Errorf("partial patch should not send unset field %q", "labels")
	}
	if gotBody["title"] != "Updated title" {
		t.Errorf("title = %v, want %q", gotBody["title"], "Updated title")
	}
	if snap.Title != "Updated title" {
		t.Errorf("snapshot Title = %q, want %q", snap.Title, "Updated title")
	}
}

func TestSyncClient_UpdateFields_InvalidType(t *testing.T) {
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("API should not be called for an invalid patch")
	})

	if _, err := client.UpdateFields(context.Background(), "9", core.FieldPatch{
		"title": 123, // wrong type
	}); err == nil {
		t.Fatal("expected error for non-string title field")
	}
}

func TestSyncClient_TransitionState(t *testing.T) {
	tests := []struct {
		name          string
		providerState string
		wantBody      map[string]string
	}{
		{"open", "open", map[string]string{"state": "open"}},
		{"closed", "closed", map[string]string{"state": "closed"}},
		{"closed as not planned", "closed+not_planned", map[string]string{"state": "closed", "state_reason": "not_planned"}},
		{"closed as completed", "closed+completed", map[string]string{"state": "closed", "state_reason": "completed"}},
		{"helper not planned", ProviderStateWithReason(StateClosed, StateReasonNotPlanned), map[string]string{"state": "closed", "state_reason": "not_planned"}},
		{"helper completed", ProviderStateWithReason(StateClosed, StateReasonCompleted), map[string]string{"state": "closed", "state_reason": "completed"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requests := 0
			var gotBody map[string]string
			client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
				requests++
				if r.Method != http.MethodPatch {
					t.Errorf("method = %s, want PATCH", r.Method)
				}
				if want := "/repos/owner/repo/issues/5"; r.URL.Path != want {
					t.Errorf("path = %s, want %s", r.URL.Path, want)
				}
				if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
					t.Errorf("failed to decode body: %v", err)
				}
				w.WriteHeader(http.StatusOK)
			})

			if err := client.TransitionState(context.Background(), "5", tt.providerState); err != nil {
				t.Fatalf("TransitionState() error = %v", err)
			}
			if requests != 1 {
				t.Errorf("requests = %d, want 1", requests)
			}
			if !maps.Equal(gotBody, tt.wantBody) {
				t.Errorf("body = %v, want %v", gotBody, tt.wantBody)
			}
		})
	}
}

// TestSyncClient_TransitionState_InvalidReason verifies an unsupported state
// and reason combination fails before any request, naming the value.
func TestSyncClient_TransitionState_InvalidReason(t *testing.T) {
	for _, providerState := range []string{
		"open+not_planned",
		"closed+other",
		"closed+",
		"+completed",
		"closed+reopened",
		"closed+completed+not_planned",
	} {
		t.Run(providerState, func(t *testing.T) {
			client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
				t.Error("API should not be called for an invalid provider state")
			})

			err := client.TransitionState(context.Background(), "5", providerState)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), strconv.Quote(providerState)) {
				t.Errorf("error %q does not name the value %q", err, providerState)
			}
		})
	}
}

// TestAddComment_Idempotent verifies that a retry which finds the idempotency
// marker already present on an existing comment does not repost.
func TestSyncClient_AddComment_Idempotent(t *testing.T) {
	posts := 0
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/3/comments":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode([]*Comment{
				{ID: 1, Body: "unrelated comment"},
				{ID: 2, Body: "synced\n\n<!-- pilot-op:key-123 -->"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/3/comments":
			posts++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(&Comment{ID: 3})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	if err := client.AddComment(context.Background(), "3", "synced", "key-123"); err != nil {
		t.Fatalf("AddComment() error = %v", err)
	}
	if posts != 0 {
		t.Errorf("posts = %d, want 0 (marker already present)", posts)
	}
}

func TestSyncClient_AddComment_PostsWhenMarkerAbsent(t *testing.T) {
	posts := 0
	var postedBody string
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/3/comments":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode([]*Comment{})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/3/comments":
			posts++
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			postedBody = body["body"]
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(&Comment{ID: 3})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	if err := client.AddComment(context.Background(), "3", "synced", "key-123"); err != nil {
		t.Fatalf("AddComment() error = %v", err)
	}
	if posts != 1 {
		t.Fatalf("posts = %d, want 1", posts)
	}
	if !strings.Contains(postedBody, "<!-- pilot-op:key-123 -->") {
		t.Errorf("posted body missing idempotency marker: %q", postedBody)
	}
}

func TestSyncClient_CreateIssue(t *testing.T) {
	var gotBody IssueInput
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/owner/repo/issues" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(&Issue{
			Number: 55,
			Title:  gotBody.Title,
			Body:   gotBody.Body,
			State:  "open",
		})
	})

	snap, err := client.CreateIssue(context.Background(), "", core.IssueDraft{
		Title:  "New issue",
		Body:   "Description",
		Labels: []string{"bug"},
	})
	if err != nil {
		t.Fatalf("CreateIssue() error = %v", err)
	}
	if snap.SequenceID != "GH-55" {
		t.Errorf("SequenceID = %q, want %q", snap.SequenceID, "GH-55")
	}
	if gotBody.Title != "New issue" {
		t.Errorf("posted title = %q, want %q", gotBody.Title, "New issue")
	}
}

func TestSyncClient_CreateIssue_ProjectIDOverridesBoundRepo(t *testing.T) {
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/other-owner/other-repo/issues" {
			t.Errorf("unexpected path: %s, want repo from projectID", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(&Issue{Number: 1})
	})

	if _, err := client.CreateIssue(context.Background(), "other-owner/other-repo", core.IssueDraft{Title: "x"}); err != nil {
		t.Fatalf("CreateIssue() error = %v", err)
	}
}

// TestSyncClient_AddComment_MultiPageIdempotencyScan verifies the idempotency
// scan paginates past the first page: a marker sitting on page 2 (behind
// commentScanPerPage comments on page 1) must still be found, so a retry
// does not double-post.
func TestSyncClient_AddComment_MultiPageIdempotencyScan(t *testing.T) {
	page1 := make([]*Comment, commentScanPerPage)
	for i := range page1 {
		page1[i] = &Comment{ID: int64(i + 1), Body: fmt.Sprintf("comment %d", i+1)}
	}
	page2 := []*Comment{
		{ID: 1000, Body: "synced\n\n<!-- pilot-op:key-999 -->"},
	}

	posts := 0
	var gotPages []string
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/3/comments":
			q := r.URL.Query()
			gotPages = append(gotPages, q.Get("page"))
			if q.Get("per_page") != strconv.Itoa(commentScanPerPage) {
				t.Errorf("per_page = %q, want %d", q.Get("per_page"), commentScanPerPage)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			if q.Get("page") == "2" {
				_ = json.NewEncoder(w).Encode(page2)
			} else {
				_ = json.NewEncoder(w).Encode(page1)
			}
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/3/comments":
			posts++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(&Comment{ID: 2000})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	if err := client.AddComment(context.Background(), "3", "synced", "key-999"); err != nil {
		t.Fatalf("AddComment() error = %v", err)
	}
	if posts != 0 {
		t.Errorf("posts = %d, want 0 (marker found on page 2, beyond a single default-sized page)", posts)
	}
	if len(gotPages) != 2 {
		t.Fatalf("expected the scan to fetch 2 pages, got %d (%v)", len(gotPages), gotPages)
	}
}

// TestSyncClient_CrossRepoNativeID_RoutesWriteToCorrectRepo is the write-scope
// regression test: listing a non-bound projectID must produce a NativeID that
// routes a subsequent write-back to the SAME repo the issue was listed from,
// not the bound repo's same-numbered issue.
func TestSyncClient_CrossRepoNativeID_RoutesWriteToCorrectRepo(t *testing.T) {
	var gotPatchPath string
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/other-owner/other-repo/issues":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode([]*Issue{{Number: 7, Title: "cross-repo issue"}})
		case r.Method == http.MethodPatch:
			gotPatchPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(&Issue{Number: 7, Title: "updated"})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	})

	snaps, _, err := client.ListAll(context.Background(), "other-owner/other-repo", "")
	if err != nil {
		t.Fatalf("ListAll() error = %v", err)
	}
	if len(snaps) != 1 {
		t.Fatalf("got %d snapshots, want 1", len(snaps))
	}
	if snaps[0].NativeID != "other-owner/other-repo#7" {
		t.Fatalf("NativeID = %q, want %q (repo-qualified, since it differs from the bound repo)", snaps[0].NativeID, "other-owner/other-repo#7")
	}

	if _, err := client.UpdateFields(context.Background(), snaps[0].NativeID, core.FieldPatch{"title": "updated"}); err != nil {
		t.Fatalf("UpdateFields() error = %v", err)
	}
	if gotPatchPath != "/repos/other-owner/other-repo/issues/7" {
		t.Errorf("PATCH path = %q, want /repos/other-owner/other-repo/issues/7 (not a silent write to the bound repo's #7)", gotPatchPath)
	}
}

// TestSyncClient_MalformedProjectID_Errors verifies a malformed projectID
// override is rejected loudly rather than silently falling back to the bound
// repo (which would look identical to a caller that meant to target a
// different repo).
func TestSyncClient_MalformedProjectID_Errors(t *testing.T) {
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("API should not be called for a malformed projectID")
	})

	if _, _, err := client.ListAll(context.Background(), "not-a-repo-slug", ""); err == nil {
		t.Fatal("ListAll(): expected error for malformed projectID")
	}
	if _, _, err := client.ListUpdatedSince(context.Background(), "not-a-repo-slug", time.Time{}, ""); err == nil {
		t.Fatal("ListUpdatedSince(): expected error for malformed projectID")
	}
	if _, err := client.CreateIssue(context.Background(), "not-a-repo-slug", core.IssueDraft{Title: "x"}); err == nil {
		t.Fatal("CreateIssue(): expected error for malformed projectID")
	}
	if _, err := client.CreateIssue(context.Background(), "/missing-owner", core.IssueDraft{Title: "x"}); err == nil {
		t.Fatal("CreateIssue(): expected error for projectID with an empty owner segment")
	}
}

// TestSyncClient_ListUpdatedSince_SinceSerializedInUTC verifies since is
// normalized to UTC before formatting: a non-UTC offset like "+02:00" embeds
// a literal "+" in the query string, which decodes as a space server-side and
// corrupts the filter.
func TestSyncClient_ListUpdatedSince_SinceSerializedInUTC(t *testing.T) {
	var gotSince string
	client := newTestSyncClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotSince = r.URL.Query().Get("since")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode([]*Issue{})
	})

	loc := time.FixedZone("CEST", 2*60*60)
	since := time.Date(2026, 1, 1, 10, 0, 0, 0, loc)

	if _, _, err := client.ListUpdatedSince(context.Background(), "", since, ""); err != nil {
		t.Fatalf("ListUpdatedSince() error = %v", err)
	}
	want := since.UTC().Format(time.RFC3339)
	if gotSince != want {
		t.Errorf("since = %q, want %q (UTC)", gotSince, want)
	}
	if strings.Contains(gotSince, " ") {
		t.Errorf("since = %q contains a space — a non-UTC offset's %q was decoded as a space", gotSince, "+")
	}
}
