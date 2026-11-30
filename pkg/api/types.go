package api

import (
	"context"
	"time"
)

// ImageTag describes a container image tag.
type ImageTag struct {
	Tag          string       `json:"tag"`
	SHA          string       `json:"sha"`
	Timestamp    time.Time    `json:"timestamp"`
	OS           OS           `json:"os,omitempty"`
	Architecture Architecture `json:"architecture,omitempty"`

	// If this is a Manifest list we need to keep them together
	Children []*ImageTag `json:"children,omitempty"`
}

func (i *ImageTag) MatchesSHA(sha string) bool {
	if sha == i.SHA {
		return true
	}
	for _, known := range i.Children {
		if known.SHA == sha {
			return true
		}
	}
	return false
}

// PublishedAt returns when the image was published upstream, and whether that
// time can be trusted. A zero time, and the epoch-0 (1970) timestamp some
// registry clients report when they cannot determine a creation time, are not
// trustworthy. The tag name and the time of the check are never used as a
// substitute for a publication time.
func (i *ImageTag) PublishedAt() (time.Time, bool) {
	if i == nil || i.Timestamp.IsZero() || i.Timestamp.Unix() <= 0 {
		return time.Time{}, false
	}
	return i.Timestamp, true
}

// ObservedFor returns how long the image had been published at the given time.
// The boolean is false when the publication time cannot be confirmed, in which
// case no observation duration can be established.
func (i *ImageTag) ObservedFor(now time.Time) (time.Duration, bool) {
	publishedAt, ok := i.PublishedAt()
	if !ok {
		return 0, false
	}
	return now.Sub(publishedAt), true
}

// PendingReason describes why a candidate image tag cannot yet be used as an
// upgrade suggestion.
type PendingReason string

const (
	// PendingReasonObservation means the candidate has a confirmed publication
	// time but has not yet been published for the configured observation
	// window.
	PendingReasonObservation PendingReason = "observation"

	// PendingReasonUnknownPublicationTime means the candidate's publication
	// time could not be confirmed, so no observation window can be established.
	PendingReasonUnknownPublicationTime PendingReason = "unknown-publication-time"
)

type Platform struct {
	OS           OS
	Architecture Architecture
}

type OS string
type Architecture string

// ImageClient represents a image registry client that can list available tags
// for image URLs.
type ImageClient interface {
	// Returns the name of the client
	Name() string

	// IsHost will return true if this client is appropriate for the given
	// host.
	IsHost(host string) bool

	// RepoImage will return the registries repository and image, from a given
	// URL path.
	RepoImageFromPath(path string) (string, string)

	// Tags will return the available tags for the given host, repo, and image
	// using that client.
	Tags(ctx context.Context, host, repo, image string) ([]ImageTag, error)
}
