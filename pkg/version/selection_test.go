package version

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jetstack/version-checker/pkg/api"
	"github.com/jetstack/version-checker/pkg/version/semver"
)

func TestSelectSemver(t *testing.T) {
	now := parseTime("2024-06-10T12:00:00Z")

	tags := []api.ImageTag{
		{Tag: "v1.0.0", Timestamp: parseTime("2024-01-01T00:00:00Z")},
		{Tag: "v1.1.0", Timestamp: parseTime("2024-05-01T00:00:00Z")},
		// Published inside the observation window.
		{Tag: "v2.0.0", Timestamp: parseTime("2024-06-10T00:00:00Z")},
	}

	tests := []struct {
		name            string
		opts            *api.Options
		now             time.Time
		expectLatest    string
		expectPending   []string
		expectReasons   []api.PendingReason
		expectNoPending bool
	}{
		{
			name:            "no observation window keeps the newest version",
			opts:            &api.Options{},
			now:             now,
			expectLatest:    "v2.0.0",
			expectNoPending: true,
		},
		{
			name:          "a newer version inside the window does not mask an older observed version",
			opts:          &api.Options{MinAge: 48 * time.Hour},
			now:           now,
			expectLatest:  "v1.1.0",
			expectPending: []string{"v2.0.0"},
			expectReasons: []api.PendingReason{api.PendingReasonObservation},
		},
		{
			name:          "a longer window withholds every candidate",
			opts:          &api.Options{MinAge: 365 * 24 * time.Hour},
			now:           now,
			expectLatest:  "",
			expectPending: []string{"v1.0.0", "v1.1.0", "v2.0.0"},
			expectReasons: []api.PendingReason{api.PendingReasonObservation, api.PendingReasonObservation, api.PendingReasonObservation},
		},
		{
			name:            "exactly at the window is eligible",
			opts:            &api.Options{MinAge: 12 * time.Hour},
			now:             now,
			expectLatest:    "v2.0.0",
			expectNoPending: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			selection := selectSemver(tt.opts, tags, tt.now)

			if tt.expectLatest == "" {
				assert.Nil(t, selection.Latest)
			} else {
				require.NotNil(t, selection.Latest)
				assert.Equal(t, tt.expectLatest, selection.Latest.Tag)
			}

			if tt.expectNoPending {
				assert.Empty(t, selection.Pending)
				return
			}

			var gotTags []string
			var gotReasons []api.PendingReason
			for _, pending := range selection.Pending {
				gotTags = append(gotTags, pending.Tag.Tag)
				gotReasons = append(gotReasons, pending.Reason)
			}
			assert.ElementsMatch(t, tt.expectPending, gotTags)
			assert.Equal(t, tt.expectReasons, gotReasons)
		})
	}
}

func TestSelectSemverUnknownPublicationTime(t *testing.T) {
	now := parseTime("2024-06-10T12:00:00Z")

	tags := []api.ImageTag{
		{Tag: "v1.0.0", Timestamp: parseTime("2024-01-01T00:00:00Z")},
		// No timestamp the registry can confirm, even though the tag name looks
		// old. It must not be treated as observed, nor as newly published.
		{Tag: "v1.1.0"},
		// An epoch-0 timestamp is a "cannot determine" signal, not "1970".
		{Tag: "v1.2.0", Timestamp: time.Unix(0, 0)},
	}

	selection := selectSemver(&api.Options{MinAge: 24 * time.Hour}, tags, now)

	require.NotNil(t, selection.Latest)
	assert.Equal(t, "v1.0.0", selection.Latest.Tag)

	require.Len(t, selection.Pending, 2)
	for _, pending := range selection.Pending {
		assert.Equal(t, api.PendingReasonUnknownPublicationTime, pending.Reason)
		assert.Zero(t, pending.ObservedFor)
	}

	// The highest version with an unconfirmed time is the most relevant pending
	// candidate to report.
	primary := selection.PrimaryPending()
	require.NotNil(t, primary)
	assert.Equal(t, "v1.2.0", primary.Tag.Tag)
	assert.Equal(t, api.PendingReasonUnknownPublicationTime, primary.Reason)
}

func TestSelectSemverNoCandidateEligible(t *testing.T) {
	now := parseTime("2024-06-10T12:00:00Z")
	tags := []api.ImageTag{
		{Tag: "v2.0.0", Timestamp: parseTime("2024-06-10T00:00:00Z")},
	}

	selection := selectSemver(&api.Options{MinAge: 48 * time.Hour}, tags, now)

	assert.Nil(t, selection.Latest)
	assert.False(t, selection.IsLatest(semver.Parse("v1.9.9")))

	primary := selection.PrimaryPending()
	require.NotNil(t, primary)
	assert.Equal(t, "v2.0.0", primary.Tag.Tag)
	assert.Equal(t, 12*time.Hour, primary.ObservedFor)
}

func TestSelectSHA(t *testing.T) {
	now := parseTime("2024-06-10T12:00:00Z")
	tags := []api.ImageTag{
		{SHA: "sha-old", Timestamp: parseTime("2024-01-01T00:00:00Z")},
		{SHA: "sha-new", Timestamp: parseTime("2024-06-09T00:00:00Z")},
	}

	t.Run("without a window the newest SHA wins", func(t *testing.T) {
		selection := selectSHA(&api.Options{UseSHA: true}, tags, now)
		require.NotNil(t, selection.Latest)
		assert.Equal(t, "sha-new", selection.Latest.SHA)
		assert.Empty(t, selection.Pending)
	})

	t.Run("a newer SHA inside the window does not mask an older observed SHA", func(t *testing.T) {
		selection := selectSHA(&api.Options{UseSHA: true, MinAge: 72 * time.Hour}, tags, now)
		require.NotNil(t, selection.Latest)
		assert.Equal(t, "sha-old", selection.Latest.SHA)
		require.Len(t, selection.Pending, 1)
		assert.Equal(t, "sha-new", selection.Pending[0].Tag.SHA)
		assert.Equal(t, api.PendingReasonObservation, selection.Pending[0].Reason)
	})

	t.Run("a SHA with no confirmed time is pending, not selected", func(t *testing.T) {
		selection := selectSHA(&api.Options{UseSHA: true, MinAge: time.Hour}, []api.ImageTag{
			{SHA: "sha-unknown"},
		}, now)
		assert.Nil(t, selection.Latest)
		require.Len(t, selection.Pending, 1)
		assert.Equal(t, api.PendingReasonUnknownPublicationTime, selection.Pending[0].Reason)
	})
}

func TestSelectionIsLatest(t *testing.T) {
	selection := &Selection{Latest: &api.ImageTag{Tag: "v1.1.0"}}

	assert.True(t, selection.IsLatest(semver.Parse("v1.1.0")))
	assert.True(t, selection.IsLatest(semver.Parse("v1.2.0")))
	assert.False(t, selection.IsLatest(semver.Parse("v1.0.9")))

	assert.False(t, (&Selection{}).IsLatest(semver.Parse("v1.0.0")))
}

func TestLatestTagFromImageUnchangedWithoutMinAge(t *testing.T) {
	// Even with publish times in the future or missing, no observation window
	// means the selection is exactly the newest semver.
	tags := []api.ImageTag{
		{Tag: "v1.0.0"},
		{Tag: "v2.0.0", Timestamp: time.Now().Add(time.Hour)},
	}

	selection := selectSemver(&api.Options{}, tags, time.Now())
	require.NotNil(t, selection.Latest)
	assert.Equal(t, "v2.0.0", selection.Latest.Tag)
}
