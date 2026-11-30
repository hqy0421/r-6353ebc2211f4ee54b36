package api

import (
	"regexp"
	"time"
)

// Options is used to describe what restrictions should be used for determining
// the latest image.
type Options struct {
	OverrideURL *string `json:"override-url,omitempty"`

	MatchRegex *string `json:"match-regex,omitempty"`

	PinMajor *int64 `json:"pin-major,omitempty"`
	PinMinor *int64 `json:"pin-minor,omitempty"`
	PinPatch *int64 `json:"pin-patch,omitempty"`

	RegexMatcher *regexp.Regexp `json:"-"`

	// UseSHA cannot be used with any other options
	UseSHA bool `json:"use-sha,omitempty"`
	// Resolve SHA to a TAG
	ResolveSHAToTags bool `json:"resolve-sha-to-tags,omitempty"`

	// UseMetaData defines whether tags with '-alpha', '-debian.0' etc. is
	// permissible.
	UseMetaData bool `json:"use-metadata,omitempty"`

	// MinAge is the minimum time an image tag must have been published before
	// it is eligible to be suggested as an upgrade. Zero disables the
	// observation window, preserving the default behaviour. Only tags whose
	// publication time can be confirmed satisfy it; unconfirmed tags are
	// reported as pending and are never suggested.
	MinAge time.Duration `json:"min-age,omitempty"`
}
