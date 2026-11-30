package search

import (
	"context"
	"time"

	"github.com/jetstack/version-checker/pkg/api"
	"github.com/jetstack/version-checker/pkg/controller/search"
	"github.com/jetstack/version-checker/pkg/version"
)

var _ search.Searcher = &FakeSearch{}

type FakeSearch struct {
	selectionF       func() (*version.Selection, error)
	resolveSHAToTagF func() (string, error)
	currentImageF    func() (*api.ImageTag, error)
}

func New() *FakeSearch {
	return &FakeSearch{
		selectionF: func() (*version.Selection, error) {
			return &version.Selection{}, nil
		},
		resolveSHAToTagF: func() (string, error) {
			return "", nil
		},
		currentImageF: func() (*api.ImageTag, error) {
			return nil, nil
		},
	}
}

// With stubs a selection whose latest candidate is the given image, with no
// withheld candidates. The current image lookup mirrors the same response.
func (f *FakeSearch) With(image *api.ImageTag, err error) *FakeSearch {
	f.selectionF = func() (*version.Selection, error) {
		return &version.Selection{Latest: image}, err
	}
	f.currentImageF = func() (*api.ImageTag, error) {
		return image, err
	}
	return f
}

// WithSelection stubs the full selection, allowing a test to describe withheld
// candidates.
func (f *FakeSearch) WithSelection(selection *version.Selection, err error) *FakeSearch {
	f.selectionF = func() (*version.Selection, error) {
		return selection, err
	}
	return f
}

// WithCurrentImage stubs only the current image lookup.
func (f *FakeSearch) WithCurrentImage(image *api.ImageTag, err error) *FakeSearch {
	f.currentImageF = func() (*api.ImageTag, error) {
		return image, err
	}
	return f
}

func (f *FakeSearch) LatestImage(context.Context, string, *api.Options) (*api.ImageTag, error) {
	selection, err := f.selectionF()
	if err != nil {
		return nil, err
	}
	return selection.Latest, nil
}

func (f *FakeSearch) SelectImage(context.Context, string, *api.Options) (*version.Selection, error) {
	return f.selectionF()
}

func (f *FakeSearch) ResolveSHAToTag(ctx context.Context, imageURL string, imageSHA string) (string, error) {
	return f.resolveSHAToTagF()
}
func (f *FakeSearch) Run(time.Duration) {
}
func (f *FakeSearch) CurrentImage(ctx context.Context, imageURL, imageSHA, imageTag string) (*api.ImageTag, error) {
	return f.currentImageF()
}
