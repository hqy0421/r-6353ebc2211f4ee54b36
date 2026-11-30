package version

import (
	"context"
	"fmt"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/jetstack/version-checker/pkg/api"
	"github.com/jetstack/version-checker/pkg/client"

	"github.com/jetstack/version-checker/pkg/cache"
	versionerrors "github.com/jetstack/version-checker/pkg/version/errors"
)

var _ cache.Handler = (*Version)(nil)

type Version struct {
	log *logrus.Entry

	client     client.ClientHandler
	imageCache *cache.Cache

	// now supplies the current time when applying an observation window. It is
	// a field so tests can control the clock.
	now func() time.Time
}

func New(log *logrus.Entry, client client.ClientHandler, cacheTimeout time.Duration) *Version {
	log = log.WithField("module", "version_getter")

	v := &Version{
		log:    log,
		client: client,
		now:    time.Now,
	}

	v.imageCache = cache.New(log, cacheTimeout, v)

	return v
}

// Now returns the version getter's current time. Callers that need to agree on
// the same clock (e.g. cache freshness checks) should use this rather than
// time.Now.
func (v *Version) Now() time.Time {
	if v.now == nil {
		return time.Now()
	}
	return v.now()
}

// SetClock overrides the version getter's time source. It exists so tests can
// drive observation windows deterministically.
func (v *Version) SetClock(now func() time.Time) {
	v.now = now
}

// LatestTagFromImage will return the latest tag given an imageURL, according
// to the given options.
func (v *Version) LatestTagFromImage(ctx context.Context, imageURL string, opts *api.Options) (*api.ImageTag, error) {
	tagsI, err := v.imageCache.Get(ctx, imageURL, imageURL, nil)
	if err != nil {
		return nil, err
	}
	tags := tagsI.([]api.ImageTag)

	if opts.UseSHA {
		tag := selectSHA(opts, tags, v.Now()).Latest
		if tag == nil {
			return nil, versionerrors.NewVersionErrorNotFound(
				"%s: failed to find latest image based on SHA", imageURL)
		}
		return tag, nil
	}

	// Preserve the semver path's error semantics: no suitable tag is a plain
	// error rather than a "version not found" error.
	return latestSemver(opts, tags)
}

// SelectTag returns the outcome of choosing an upgrade candidate, including
// the candidates that are withheld by the observation window. The returned
// selection is never nil; its Latest field is nil when no tag qualifies.
func (v *Version) SelectTag(ctx context.Context, imageURL string, opts *api.Options) (*Selection, error) {
	tagsI, err := v.imageCache.Get(ctx, imageURL, imageURL, nil)
	if err != nil {
		return nil, err
	}
	tags := tagsI.([]api.ImageTag)

	if opts.UseSHA {
		return selectSHA(opts, tags, v.Now()), nil
	}

	return selectSemver(opts, tags, v.Now()), nil
}

// ResolveSHAToTag Resolve a SHA to a tag if possible
func (v *Version) ResolveSHAToTag(ctx context.Context, imageURL string, imageSHA string) (string, error) {
	tagsI, err := v.imageCache.Get(ctx, imageURL, imageURL, nil)
	if err != nil {
		return "", err
	}
	tags := tagsI.([]api.ImageTag)

	for i := range tags {
		if tags[i].MatchesSHA(imageSHA) {
			return tags[i].Tag, nil
		}
	}

	return "", nil
}

// Fetch returns the given image tags for a given image URL.
func (v *Version) Fetch(ctx context.Context, imageURL string, _ *api.Options) (interface{}, error) {
	// fetch tags from image URL
	tags, err := v.client.Tags(ctx, imageURL)
	if err != nil {
		return nil, fmt.Errorf("failed to get tags from remote registry for %q: %s",
			imageURL, err)
	}

	// respond with no version found if no manifests were found to prevent
	// needlessly querying a bad URL.
	if len(tags) == 0 {
		return nil, versionerrors.NewVersionErrorNotFound("no tags found for given image URL: %q", imageURL)
	}
	v.log.WithField("image", imageURL).Debugf("fetched %v tags", len(tags))

	return tags, nil
}
func (v *Version) CurrentImage(ctx context.Context, imageURL, imageSHA, imageTag string) (*api.ImageTag, error) {
	tagsI, err := v.imageCache.Get(ctx, imageURL, imageURL, nil)
	if err != nil {
		return nil, err
	}
	tags := tagsI.([]api.ImageTag)

	// Prefer an exact digest (SHA) match; fall back to a tag match so that
	// manifest-list images (whose running platform SHA may not appear in the
	// tag list) are still recognised as present upstream.
	var tagMatch *api.ImageTag
	for i := range tags {
		if tags[i].SHA == imageSHA {
			return &tags[i], nil
		}
		for _, child := range tags[i].Children {
			if child.SHA == imageSHA {
				return child, nil
			}
		}
		if tagMatch == nil && imageTag != "" && tags[i].Tag == imageTag {
			tagMatch = &tags[i]
		}
	}
	return tagMatch, nil // nil == not found upstream (unavailable)
}
