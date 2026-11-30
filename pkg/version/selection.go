package version

import (
	"time"

	"github.com/jetstack/version-checker/pkg/api"
	"github.com/jetstack/version-checker/pkg/version/semver"
)

// Selection is the outcome of choosing an upgrade candidate from the tags that
// satisfy the given options.
type Selection struct {
	// Latest is the tag that should be suggested as an upgrade. It is nil when
	// no candidate has been published for the configured observation window.
	Latest *api.ImageTag

	// Pending holds the candidates that were withheld because they are still
	// within the observation window, or because their publication time could
	// not be confirmed. It is empty when no observation window is configured.
	Pending []PendingCandidate
}

// PrimaryPending returns the most relevant withheld candidate, or nil if none
// were withheld. For semver selection this is the highest qualifying version;
// unknown publication times do not change the ordering, only the reported
// reason.
func (s *Selection) PrimaryPending() *PendingCandidate {
	if s == nil || len(s.Pending) == 0 {
		return nil
	}

	primary := &s.Pending[0]
	for i := 1; i < len(s.Pending); i++ {
		if isBetterPending(&s.Pending[i], primary) {
			primary = &s.Pending[i]
		}
	}
	return primary
}

// PendingCandidate is a candidate that was considered but could not be used.
type PendingCandidate struct {
	Tag    *api.ImageTag
	Reason api.PendingReason

	// ObservedFor is how long the tag had been published when the selection
	// was made. It is only meaningful when Reason is
	// api.PendingReasonObservation.
	ObservedFor time.Duration
}

// IsLatest reports whether the currently running tag is, or is newer than, the
// candidate selected as the upgrade. A selection with no candidate is never
// "latest": an upgrade is withheld, not satisfied.
func (s *Selection) IsLatest(current *semver.SemVer) bool {
	if s == nil || s.Latest == nil {
		return false
	}
	return !current.LessThan(semver.Parse(s.Latest.Tag))
}

// selectSemver chooses the best upgrade candidate from the given tags,
// according to the configured options.
//
// When MinAge is zero, the newest suitable semver is returned unchanged.
//
// When MinAge is set, the observation window gates candidate selection: only
// tags whose publication time can be confirmed and which have been published
// for at least MinAge may be suggested. This guarantees that a newer release
// still inside its observation window never masks an older release that has
// already been observed for long enough. Tags whose publication time cannot be
// confirmed are never suggested, and are instead reported as pending so the
// caller can surface that the upgrade cannot yet be confirmed.
func selectSemver(opts *api.Options, tags []api.ImageTag, now time.Time) *Selection {
	if opts.MinAge <= 0 {
		latestImageTag := latestSemverIgnoringAge(opts, tags)
		return &Selection{Latest: latestImageTag}
	}

	var (
		latestImageTag *api.ImageTag
		latestV        *semver.SemVer
		pending        []PendingCandidate
	)

	for i := range tags {
		v := semver.Parse(tags[i].Tag)

		if shouldSkipTag(opts, v) {
			continue
		}

		candidate := PendingCandidate{Tag: &tags[i]}

		observedFor, confirmed := tags[i].ObservedFor(now)
		switch {
		case !confirmed:
			candidate.Reason = api.PendingReasonUnknownPublicationTime
		case observedFor < opts.MinAge:
			candidate.Reason = api.PendingReasonObservation
			candidate.ObservedFor = observedFor
		default:
			if isBetterSemVer(opts, latestV, v, latestImageTag, &tags[i]) {
				latestV = v
				latestImageTag = &tags[i]
			}
			continue
		}

		pending = append(pending, candidate)
	}

	return &Selection{
		Latest:  latestImageTag,
		Pending: pending,
	}
}

// selectSHA chooses the best upgrade candidate when comparing by SHA. The same
// observation window rules apply as for selectSemver.
func selectSHA(opts *api.Options, tags []api.ImageTag, now time.Time) *Selection {
	if opts.MinAge <= 0 {
		latestTag := latestSHAIgnoringAge(opts, tags)
		return &Selection{Latest: latestTag}
	}

	var (
		latestTag *api.ImageTag
		pending   []PendingCandidate
	)

	for i := range tags {
		if shouldSkipSHA(opts, tags[i].Tag) {
			continue
		}

		candidate := PendingCandidate{Tag: &tags[i]}

		observedFor, confirmed := tags[i].ObservedFor(now)
		switch {
		case !confirmed:
			candidate.Reason = api.PendingReasonUnknownPublicationTime
		case observedFor < opts.MinAge:
			candidate.Reason = api.PendingReasonObservation
			candidate.ObservedFor = observedFor
		default:
			if latestTag == nil || tags[i].Timestamp.After(latestTag.Timestamp) {
				latestTag = &tags[i]
			}
			continue
		}

		pending = append(pending, candidate)
	}

	return &Selection{
		Latest:  latestTag,
		Pending: pending,
	}
}

// isBetterPending reports whether a should be preferred over b when reporting
// the primary withheld candidate.
func isBetterPending(a, b *PendingCandidate) bool {
	av, bv := semver.Parse(a.Tag.Tag), semver.Parse(b.Tag.Tag)
	if !av.Equal(bv) {
		return bv.LessThan(av)
	}
	if !a.Tag.Timestamp.Equal(b.Tag.Timestamp) {
		return a.Tag.Timestamp.After(b.Tag.Timestamp)
	}
	// Prefer a candidate whose state is known: an observed candidate whose
	// window has not elapsed is closer to being usable than one whose
	// publication time cannot be confirmed at all.
	return a.Reason == api.PendingReasonObservation &&
		b.Reason == api.PendingReasonUnknownPublicationTime
}
