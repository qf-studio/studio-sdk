package forgejo

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/qf-studio/studio-sdk/sdk/testutil"
)

func TestNewClient_Validation(t *testing.T) {
	if _, err := NewClient("tok", "invalid", "https://fg.example.com"); err == nil {
		t.Fatal("expected error for missing owner/repo")
	}
	if _, err := NewClient("tok", "example-org/service", ""); err == nil {
		t.Fatal("expected error for empty baseURL")
	}
	c, err := NewClient("tok", "/example-org/service/", "https://fg.example.com/")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.owner != "example-org" || c.repo != "service" || c.baseURL != "https://fg.example.com" {
		t.Fatalf("unexpected parsed fields: %+v", c)
	}
}

func TestClient_CreatePR_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/repos/example-org/service/pulls" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "token test-secret-token" {
			t.Fatalf("Authorization header = %q, want %q", got, "token test-secret-token")
		}
		var req CreatePRRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if req.Head != "pilot/PLANE-2" || req.Base != "main" || req.Title != "PLANE-2: Add README" {
			t.Fatalf("unexpected payload: %+v", req)
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(PullRequest{
			Number:  7,
			HTMLURL: "https://forgejo.example.com/example-org/service/pulls/7",
		})
	}))
	defer srv.Close()

	c, err := NewClient("test-secret-token", "example-org/service", srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	url, err := c.CreatePR(context.Background(), "pilot/PLANE-2", "main", "PLANE-2: Add README", "Body text")
	if err != nil {
		t.Fatalf("CreatePR: %v", err)
	}
	if url != "https://forgejo.example.com/example-org/service/pulls/7" {
		t.Fatalf("got URL %q", url)
	}
}

func TestClient_CreatePR_ConflictRecoversExisting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"message":"pull request already exists"}`))
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/example-org/service/pulls" {
			_ = json.NewEncoder(w).Encode([]PullRequest{
				{
					Number:  5,
					HTMLURL: "https://forgejo.example.com/example-org/service/pulls/5",
					Head:    &PRBranch{Ref: "pilot/PLANE-2"},
				},
			})
			return
		}
		t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()

	c, err := NewClient("tok", "example-org/service", srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	url, err := c.CreatePR(context.Background(), "pilot/PLANE-2", "main", "Title", "Body")
	if err != nil {
		t.Fatalf("CreatePR: %v", err)
	}
	if url != "https://forgejo.example.com/example-org/service/pulls/5" {
		t.Fatalf("got URL %q, want existing PR URL", url)
	}
}

// TestClient_ErrorsDoNotLeakToken covers the worst cases: a transport error
// that prints the full request, and a server that echoes the request (with
// the Authorization header) in the error body.
func TestClient_ErrorsDoNotLeakToken(t *testing.T) {
	ctx := context.Background()
	var texts []string

	collect := func(err error) {
		t.Helper()
		texts = append(texts, testutil.ErrText(t, err))
	}

	failing, err := NewClient(testutil.CanaryToken, "example-org/service", "https://fg.example.com",
		WithHTTPClient(&http.Client{Transport: testutil.FailingTransport()}))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = failing.GetRepo(ctx)
	collect(err)
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		t.Fatalf("errors.As(err, *url.Error) = false; err = %v", err)
	}
	texts = append(texts, urlErr.Error())
	_, err = failing.CreatePR(ctx, "a", "main", "t", "b")
	collect(err)

	for _, status := range []int{http.StatusUnauthorized, http.StatusConflict, http.StatusInternalServerError} {
		srv := testutil.EchoServer(t, status)
		echo, err := NewClient(testutil.CanaryToken, "example-org/service", srv.URL)
		if err != nil {
			t.Fatalf("NewClient: %v", err)
		}
		_, err = echo.GetRepo(ctx)
		collect(err)
		_, err = echo.CreatePR(ctx, "a", "main", "t", "b")
		collect(err)
	}

	testutil.AssertNoCanaryLeak(t, testutil.CanaryToken, texts...)
}

func TestClient_GetRepo_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/repos/example-org/service" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(Repository{
			ID:            3,
			FullName:      "example-org/service",
			HTMLURL:       "https://forgejo.example.com/example-org/service",
			DefaultBranch: "main",
		})
	}))
	defer srv.Close()

	c, err := NewClient("tok", "example-org/service", srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	repo, err := c.GetRepo(context.Background())
	if err != nil {
		t.Fatalf("GetRepo: %v", err)
	}
	if repo.FullName != "example-org/service" || repo.DefaultBranch != "main" {
		t.Fatalf("unexpected repository: %+v", repo)
	}
}

// conflictServer answers each POST with 409 and hands each GET of the open PR
// list to list.
func conflictServer(t *testing.T, list http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"message":"pull request already exists"}`))
			return
		}
		list(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestClient_CreatePR_ConflictFindsPROnLaterPage(t *testing.T) {
	var pages []string
	srv := conflictServer(t, func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		var prs []PullRequest
		switch page {
		case "1", "2":
			for i := 0; i < openPRPageSize; i++ {
				prs = append(prs, PullRequest{Head: &PRBranch{Ref: "other"}})
			}
		case "3":
			prs = []PullRequest{{
				HTMLURL: "https://forgejo.example.com/example-org/service/pulls/120",
				Head:    &PRBranch{Ref: "pilot/PLANE-2"},
			}}
		}
		_ = json.NewEncoder(w).Encode(prs)
	})

	c, err := NewClient("tok", "example-org/service", srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	got, err := c.CreatePR(context.Background(), "pilot/PLANE-2", "main", "Title", "Body")
	if err != nil {
		t.Fatalf("CreatePR: %v", err)
	}
	if got != "https://forgejo.example.com/example-org/service/pulls/120" {
		t.Fatalf("got URL %q, want the PR on page 3", got)
	}
	if strings.Join(pages, ",") != "1,2,3" {
		t.Fatalf("pages read = %v, want 1,2,3", pages)
	}
}

func TestClient_CreatePR_ConflictNoMatchReturnsConflict(t *testing.T) {
	requests := 0
	srv := conflictServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		prs := []PullRequest{}
		if r.URL.Query().Get("page") == "1" {
			prs = append(prs, PullRequest{Head: &PRBranch{Ref: "other"}})
		}
		_ = json.NewEncoder(w).Encode(prs)
	})

	c, err := NewClient("tok", "example-org/service", srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = c.CreatePR(context.Background(), "pilot/PLANE-2", "main", "Title", "Body")
	var ae *apiError
	if !errors.As(err, &ae) || ae.statusCode != http.StatusConflict {
		t.Fatalf("err = %v, want the 409 API error", err)
	}
	if requests != 2 {
		t.Fatalf("list requests = %d, want 2 (stop at the empty page)", requests)
	}
}

func TestClient_CreatePR_ConflictLookupErrorIsReported(t *testing.T) {
	srv := conflictServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"lookup exploded"}`))
	})

	c, err := NewClient("tok", "example-org/service", srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	_, err = c.CreatePR(context.Background(), "pilot/PLANE-2", "main", "Title", "Body")
	if err == nil {
		t.Fatal("expected error")
	}
	text := err.Error()
	if !strings.Contains(text, "status 409") || !strings.Contains(text, "status 500") || !strings.Contains(text, "lookup exploded") {
		t.Fatalf("error must carry the 409 error and the lookup error, got: %v", err)
	}
}
