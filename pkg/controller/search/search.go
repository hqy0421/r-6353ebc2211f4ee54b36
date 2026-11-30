package search

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/jetstack/version-checker/pkg/api"
	"github.com/jetstack/version-checker/pkg/cache"
	"github.com/jetstack/version-checker/pkg/version"
)

// Searcher is the interface for Search to facilitate testing.
type Searcher interface {
	LatestImage(context.Context, string, *api.Options) (*api.ImageTag, error)
	SelectImage(context.Context, string, *api.Options) (*version.Selection, error)
	ResolveSHAToTag(ctx context.Context, imageURL string, imageSHA string) (string, error)
	CurrentImage(ctx context.Context, imageURL, imageSHA, imageTag string) (*api.ImageTag, error)
}

// Ensure The search Struct implements a cacheHandler
var _ cache.Handler = (*Search)(nil)

// Search is the implementation for the searching and caching of image URLs.
type Search struct {
	log *logrus.Entry

	versionGetter *version.Version
	searchCache   *cache.Cache
}

// New creates a new Search for querying searches over image tags.
func New(log *logrus.Entry, cacheTimeout time.Duration, versionGetter *version.Version) *Search {
	s := &Search{
		log:           log.WithField("module", "search"),
		versionGetter: versionGetter,
	}

	s.searchCache = cache.New(s.log, cacheTimeout, s)

	return s
}

// now returns the current time, sourced from the version getter so that cache
// freshness checks agree with the clock used to build the cached selection.
func (s *Search) now() time.Time {
	if s.versionGetter == nil {
		return time.Now()
	}
	return s.versionGetter.Now()
}

func (s *Search) Fetch(ctx context.Context, imageURL string, opts *api.Options) (any, error) {
	return s.versionGetter.SelectTag(ctx, imageURL, opts)
}

// LatestImage will get the latestImage image given an image URL and
// options. If not found in the cache, or is too old, then will do a fresh
// lookup and commit to the cache.
func (s *Search) LatestImage(ctx context.Context, imageURL string, opts *api.Options) (*api.ImageTag, error) {
	selectImage, err := s.SelectImage(ctx, imageURL, opts)
	if err != nil {
		return nil, err
	}

	return selectImage.Latest, nil
}

// SelectImage returns the full candidate selection, including any candidates
// withheld by the observation window.
//
// When an observation window is configured, a cached selection is only reused
// if it already reflects the current state: it must not rely on candidates
// whose publication time is unconfirmed, and any withheld candidate must still
// be inside its window. Otherwise a fresh lookup is made, so the selection is
// never held back by a stale cache entry beyond the point where a candidate
// matures.
func (s *Search) SelectImage(ctx context.Context, imageURL string, opts *api.Options) (*version.Selection, error) {
	hashIndex, err := calculateHashIndex(imageURL, opts)
	if err != nil {
		return nil, err
	}

	if opts.MinAge > 0 {
		return s.selectImageWithObservation(ctx, hashIndex, imageURL, opts)
	}

	item, err := s.searchCache.Get(ctx, hashIndex, imageURL, opts)
	if err != nil {
		return nil, err
	}

	return item.(*version.Selection), nil
}

func (s *Search) selectImageWithObservation(ctx context.Context, hashIndex, imageURL string, opts *api.Options) (*version.Selection, error) {
	item, found := s.searchCache.GetNoFetch(hashIndex)
	if found {
		selection, ok := item.(*version.Selection)
		if ok && s.selectionStillFresh(selection, opts) {
			return selection, nil
		}

		s.log.WithField("image", imageURL).
			Debug("observation window state changed, refreshing candidate selection")
	}

	selection, err := s.versionGetter.SelectTag(ctx, imageURL, opts)
	if err != nil {
		return nil, err
	}

	s.searchCache.Update(hashIndex, selection)

	return selection, nil
}

// selectionStillFresh reports whether a cached selection can be reused. A
// cached selection is stale if it withheld candidates whose observation window
// has since elapsed, or if it depended on candidates whose publication time was
// unconfirmed (which a fresh lookup might now confirm).
func (s *Search) selectionStillFresh(selection *version.Selection, opts *api.Options) bool {
	now := s.now()

	for _, pending := range selection.Pending {
		if pending.Reason != api.PendingReasonObservation {
			return false
		}

		observedFor, confirmed := pending.Tag.ObservedFor(now)
		if !confirmed || observedFor >= opts.MinAge {
			return false
		}
	}

	return true
}

func (s *Search) ResolveSHAToTag(ctx context.Context, imageURL string, imageSHA string) (string, error) {
	tag, err := s.versionGetter.ResolveSHAToTag(ctx, imageURL, imageSHA)
	if err != nil {
		return "", fmt.Errorf("failed to resolve sha to tag: %w", err)
	}

	return tag, err
}

func (s *Search) CurrentImage(ctx context.Context, imageURL, imageSHA, imageTag string) (*api.ImageTag, error) {
	return s.versionGetter.CurrentImage(ctx, imageURL, imageSHA, imageTag)
}

// calculateHashIndex returns a hash index given an imageURL and options.
func calculateHashIndex(imageURL string, opts *api.Options) (string, error) {
	optsJSON, err := json.Marshal(opts)
	if err != nil {
		return "", fmt.Errorf("failed to marshal options: %s", err)
	}

	hash := fnv.New32()
	if _, err := hash.Write(append(optsJSON, []byte(imageURL)...)); err != nil {
		return "", fmt.Errorf("failed to calculate search hash: %s", err)
	}

	return fmt.Sprintf("%d", hash.Sum32()), nil
}
