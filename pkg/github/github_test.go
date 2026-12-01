package github

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jovandeginste/personalactivity/pkg/activity"
	"github.com/stretchr/testify/require"
)

func TestCollectSkipsWhenNoTokenFound(t *testing.T) {
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_ENTERPRISE_TOKEN", "")
	t.Setenv("GITHUB_ENTERPRISE_TOKEN", "")
	t.Setenv("GH_HOST", "github.com")
	t.Setenv("GH_PATH", "/nonexistent")
	t.Setenv("PATH", t.TempDir())

	events, err := New().Collect(context.Background(), activity.Range{From: nil, To: nil})
	require.NoError(t, err)
	require.Empty(t, events)
}

func TestResolveAuthReadsHostsYML(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("GH_CONFIG_DIR", cfgDir)
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_HOST", "")

	hostsYML := "github.com:\n    user: jovandeginste\n    users:\n        jovandeginste:\n            oauth_token: cfg-token\n"
	require.NoError(t, os.WriteFile(filepath.Join(cfgDir, "hosts.yml"), []byte(hostsYML), 0o600))

	host, token := resolveAuth(context.Background())
	require.Equal(t, "github.com", host)
	require.Equal(t, "cfg-token", token)
}

func TestCollectFetchesCommitsAndEvents(t *testing.T) {
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	t.Setenv("GH_HOST", "github.com")
	t.Setenv("GH_TOKEN", "test-token")

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/user", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer test-token", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")

		_, _ = fmt.Fprint(w, `{"login":"jovandeginste"}`)
	})
	mux.HandleFunc("/api/v3/search/commits", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "author:jovandeginste", r.URL.Query().Get("q"))
		w.Header().Set("Content-Type", "application/json")

		_, _ = fmt.Fprint(w, `{"total_count":1,"items":[{"sha":"862ed661e0866d84cacab9b2756da3fae5e32038","html_url":"https://github.com/jovandeginste/personalactivity/commit/862ed66","repository":{"full_name":"jovandeginste/personalactivity"},"commit":{"message":"feat(github): add provider\n\nDetails here","author":{"date":"2026-10-31T09:59:00Z"}}}]}`)
	})
	mux.HandleFunc("/api/v3/users/jovandeginste/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		_, _ = fmt.Fprint(w, `[
			{"id":"1","type":"PushEvent","actor":{"login":"jovandeginste"},"repo":{"name":"jovandeginste/personalactivity"},"created_at":"2026-10-31T10:00:00Z","payload":{"ref":"refs/heads/main","head":"862ed661e0866d84cacab9b2756da3fae5e32038","before":"7f86d067e3a0177f62c94d77c5bf909fa3d0e52d"}},
			{"id":"2","type":"IssueCommentEvent","actor":{"login":"jovandeginste"},"repo":{"name":"jovandeginste/workout-tracker"},"created_at":"2026-10-31T11:00:00Z","payload":{"action":"created","issue":{"number":885,"title":"Fix bug"},"comment":{"body":"Looks good!\n","html_url":"https://github.com/jovandeginste/workout-tracker/issues/885#issuecomment-1"}}}
		]`)
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	events, err := Source{baseURL: server.URL + "/api/v3/"}.Collect(context.Background(), activity.Range{From: nil, To: nil})
	require.NoError(t, err)
	require.Len(t, events, 2)

	require.Equal(t, "github", events[0].Source)
	require.Equal(t, "jovandeginste/personalactivity", events[0].Topic)
	require.Equal(t, "feat(github): add provider", events[0].Summary)
	require.Equal(t, "commit", events[0].Attributes["type"])
	require.Equal(t, "862ed661e0866d84cacab9b2756da3fae5e32038", events[0].Attributes["sha"])

	require.Equal(t, "github", events[1].Source)
	require.Equal(t, "jovandeginste/workout-tracker", events[1].Topic)
	require.Equal(t, "commented on #885 Fix bug: Looks good!", events[1].Summary)
	require.Equal(t, "IssueCommentEvent", events[1].Attributes["type"])
	require.Equal(t, "885", events[1].Attributes["issue"])
}

func TestCommitQueryIncludesDateRange(t *testing.T) {
	from := time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)

	require.Equal(t, "author:jo", commitQuery("jo", activity.Range{From: nil, To: nil}))
	require.Equal(t, "author:jo author-date:2026-10-25..2026-10-27", commitQuery("jo", activity.Range{From: &from, To: &to}))
	require.Equal(t, "author:jo author-date:>=2026-10-25", commitQuery("jo", activity.Range{From: &from, To: nil}))
	require.Equal(t, "author:jo author-date:<2026-10-28", commitQuery("jo", activity.Range{From: nil, To: &to}))
}

func TestCollectSendsDateRangeAndFiltersEvents(t *testing.T) {
	t.Setenv("GH_CONFIG_DIR", t.TempDir())
	t.Setenv("GH_HOST", "github.com")
	t.Setenv("GH_TOKEN", "test-token")

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/user", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		_, _ = fmt.Fprint(w, `{"login":"jovandeginste"}`)
	})
	mux.HandleFunc("/api/v3/search/commits", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "author:jovandeginste author-date:2026-10-30..2026-10-31", r.URL.Query().Get("q"))
		w.Header().Set("Content-Type", "application/json")

		_, _ = fmt.Fprint(w, `{"total_count":1,"items":[{"sha":"inside","repository":{"full_name":"jovandeginste/personalactivity"},"commit":{"message":"inside range","author":{"date":"2026-10-30T09:00:00Z"}}}]}`)
	})
	mux.HandleFunc("/api/v3/users/jovandeginste/events", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		_, _ = fmt.Fprint(w, `[
			{"id":"1","type":"WatchEvent","actor":{"login":"jovandeginste"},"repo":{"name":"jovandeginste/personalactivity"},"created_at":"2026-10-30T10:00:00Z","payload":{"action":"started"}},
			{"id":"2","type":"WatchEvent","actor":{"login":"jovandeginste"},"repo":{"name":"jovandeginste/workout-tracker"},"created_at":"2026-10-20T10:00:00Z","payload":{"action":"started"}}
		]`)
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	from := time.Date(2026, 10, 30, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)

	events, err := Source{baseURL: server.URL + "/api/v3/"}.Collect(context.Background(), activity.Range{From: &from, To: &to})
	require.NoError(t, err)
	require.Len(t, events, 2)
	require.Equal(t, "inside range", events[0].Summary)
	require.Equal(t, "starred repository", events[1].Summary)
	require.Equal(t, "jovandeginste/personalactivity", events[1].Topic)
}
