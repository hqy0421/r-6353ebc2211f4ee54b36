package search

import (
	"context"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jetstack/version-checker/pkg/api"
	"github.com/jetstack/version-checker/pkg/version"
)

// staticTagsClient serves a fixed set of tags.
type staticTagsClient struct {
	tags []api.ImageTag
}

func (c *staticTagsClient) Tags(context.Context, string) ([]api.ImageTag, error) {
	return c.tags, nil
}

// clock is a controllable time source shared by the version getter.
type clock struct {
	now time.Time
}

func (c *clock) Now() time.Time { return c.now }

func newTestSearch(t *testing.T, start time.Time, tags []api.ImageTag, cacheTimeout time.Duration) (*Search, *clock) {
	t.Helper()

	c := &clock{now: start}
	versionGetter := version.New(logrus.NewEntry(logrus.New()), &staticTagsClient{tags: tags}, time.Hour)
	versionGetter.SetClock(c.Now)

	return New(logrus.NewEntry(logrus.New()), cacheTimeout, versionGetter), c
}

func TestSelectImageRefreshesWhenPendingCandidateMatures(t *testing.T) {
	now := time.Date(2024, 6, 10, 12, 0, 0, 0, time.UTC)

	tags := []api.ImageTag{
		{Tag: "v1.0.0", Timestamp: now.Add(-30 * 24 * time.Hour)},
		{Tag: "v2.0.0", Timestamp: now.Add(-time.Hour)},
	}

	s, clk := newTestSearch(t, now, tags, 24*time.Hour)

	opts := &api.Options{MinAge: 48 * time.Hour}
	imageURL := "example.com/image"

	// v2.0.0 is still being observed, so the older v1.0.0 is the suggestion.
	selection, err := s.SelectImage(context.Background(), imageURL, opts)
	require.NoError(t, err)
	require.NotNil(t, selection.Latest)
	assert.Equal(t, "v1.0.0", selection.Latest.Tag)
	require.Len(t, selection.Pending, 1)
	assert.Equal(t, "v2.0.0", selection.Pending[0].Tag.Tag)

	// Advance beyond the observation window but stay well within the cache
	// timeout. A naive cache would keep serving the stale selection; the
	// maturation of the pending candidate must trigger a refresh instead.
	clk.now = now.Add(49 * time.Hour)

	selection, err = s.SelectImage(context.Background(), imageURL, opts)
	require.NoError(t, err)
	require.NotNil(t, selection.Latest)
	assert.Equal(t, "v2.0.0", selection.Latest.Tag, "the matured candidate must not be held back by the cache")
	assert.Empty(t, selection.Pending)
}

func TestSelectImageWithoutMinAge(t *testing.T) {
	now := time.Date(2024, 6, 10, 12, 0, 0, 0, time.UTC)

	tags := []api.ImageTag{
		{Tag: "v1.0.0", Timestamp: now.Add(-30 * 24 * time.Hour)},
		{Tag: "v2.0.0", Timestamp: now.Add(-time.Hour)},
	}

	s, _ := newTestSearch(t, now, tags, 24*time.Hour)

	image, err := s.LatestImage(context.Background(), "example.com/image", &api.Options{})
	require.NoError(t, err)
	require.NotNil(t, image)
	assert.Equal(t, "v2.0.0", image.Tag)
}

func TestSelectionStillFresh(t *testing.T) {
	now := time.Date(2024, 6, 10, 12, 0, 0, 0, time.UTC)
	clk := &clock{now: now}
	versionGetter := version.New(logrus.NewEntry(logrus.New()), &staticTagsClient{}, time.Hour)
	versionGetter.SetClock(clk.Now)
	s := New(logrus.NewEntry(logrus.New()), 24*time.Hour, versionGetter)

	t.Run("a selection with no pending candidates is fresh", func(t *testing.T) {
		selection := &version.Selection{Latest: &api.ImageTag{Tag: "v1.0.0"}}
		assert.True(t, s.selectionStillFresh(selection, &api.Options{MinAge: 24 * time.Hour}))
	})

	t.Run("a pending candidate still inside its window is fresh", func(t *testing.T) {
		selection := &version.Selection{
			Pending: []version.PendingCandidate{
				{
					Tag:         &api.ImageTag{Tag: "v2.0.0", Timestamp: now.Add(-time.Hour)},
					Reason:      api.PendingReasonObservation,
					ObservedFor: time.Hour,
				},
			},
		}
		assert.True(t, s.selectionStillFresh(selection, &api.Options{MinAge: 48 * time.Hour}))
	})

	t.Run("a pending candidate whose window has elapsed is stale", func(t *testing.T) {
		selection := &version.Selection{
			Latest: &api.ImageTag{Tag: "v1.0.0"},
			Pending: []version.PendingCandidate{
				{
					Tag:         &api.ImageTag{Tag: "v2.0.0", Timestamp: now.Add(-50 * time.Hour)},
					Reason:      api.PendingReasonObservation,
					ObservedFor: 50 * time.Hour,
				},
			},
		}
		assert.False(t, s.selectionStillFresh(selection, &api.Options{MinAge: 48 * time.Hour}))
	})

	t.Run("a pending candidate with unknown publication time is stale", func(t *testing.T) {
		selection := &version.Selection{
			Pending: []version.PendingCandidate{
				{
					Tag:    &api.ImageTag{Tag: "v2.0.0"},
					Reason: api.PendingReasonUnknownPublicationTime,
				},
			},
		}
		assert.False(t, s.selectionStillFresh(selection, &api.Options{MinAge: 24 * time.Hour}))
	})
}
