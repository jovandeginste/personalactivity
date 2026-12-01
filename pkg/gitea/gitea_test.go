package gitea

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/jovandeginste/personalactivity/pkg/activity"
	"github.com/stretchr/testify/require"
)

func TestCollectSkipsWhenGiteaAPIEnvNotSet(t *testing.T) {
	t.Setenv("GITEA_API", "")

	events, err := New("user").Collect(context.Background(), activity.Range{})
	require.NoError(t, err)
	require.Empty(t, events)
}

func TestCommitEventsCreatesAnEventForEachCommit(t *testing.T) {
	item := feedEvent{OpType: "commit_repo"}
	item.Repo.FullName = "ceif-lnx/example"
	item.Content = `{"Commits":[{"Sha1":"first","Message":"First commit\n","Timestamp":"2026-10-30T15:29:17+01:00"},{"Sha1":"second","Message":"Second commit","Timestamp":"2026-10-30T16:29:17+01:00"}]}`

	events, err := commitEvents(item)
	require.NoError(t, err)
	require.Len(t, events, 2)
	require.Equal(t, "First commit", events[0].Summary)
	require.Equal(t, "first", events[0].Attributes["sha1"])
	require.True(t, events[0].Date.Before(events[1].Date))
}

func TestCommitEventsSkipsEmptyContent(t *testing.T) {
	events, err := commitEvents(feedEvent{OpType: "commit_repo"})
	require.NoError(t, err)
	require.Empty(t, events)
}

func TestFeedURLIncludesDayPageAndLimit(t *testing.T) {
	requestURL, err := url.Parse(feedURL("https://gitea.example/api/v1", "jovandeginste", "2026-10-30", 2))
	require.NoError(t, err)
	require.Equal(t, "/api/v1/users/jovandeginste/activities/feeds", requestURL.Path)
	require.Equal(t, "2026-10-30", requestURL.Query().Get("date"))
	require.Equal(t, "2", requestURL.Query().Get("page"))
	require.Equal(t, "50", requestURL.Query().Get("limit"))
}

func TestFeedURLOmitsDateWithoutRange(t *testing.T) {
	requestURL, err := url.Parse(feedURL("https://gitea.example/api/v1", "jovandeginste", "", 1))
	require.NoError(t, err)
	require.False(t, requestURL.Query().Has("date"))
}

func TestFeedDatesCoversRangeWithMargin(t *testing.T) {
	from := time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)

	require.Equal(t, []string{"2026-10-24", "2026-10-25", "2026-10-26", "2026-10-27"}, feedDates(activity.Range{From: &from, To: &to}))
}

func TestFeedDatesFallsBackToSingleUnfilteredQuery(t *testing.T) {
	require.Equal(t, []string{""}, feedDates(activity.Range{From: nil, To: nil}))
}

func TestFeedDatesLimitsLargeRanges(t *testing.T) {
	from := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	days := feedDates(activity.Range{From: &from, To: &to})
	require.LessOrEqual(t, len(days), maxFeedDays)
	require.Equal(t, "2025-01-01", days[0])
	require.Equal(t, "2026-01-01", days[len(days)-1])
}
