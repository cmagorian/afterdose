// Package source defines what every data source provides.
//
// Dexcom and CareLink are both OAuth 2.0 services that return one span of data
// at a time, so one interface covers both. The sync job and the API work only
// with this interface and never ask which source they hold.
package source

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"

	"golang.org/x/oauth2"

	"afterdose/internal/model"
)

// Source is one place patient data comes from.
type Source interface {
	// Name is the key stored on links, such as "dexcom".
	Name() string

	// Label is the name a person reads, such as "Dexcom G7".
	Label() string

	// OAuth describes how a patient authorizes this source.
	OAuth() *oauth2.Config

	// Sandbox reports whether the data is made up by the provider for testing.
	Sandbox() bool

	// Pull fetches one span of data. The client already carries a valid token.
	// Every returned row carries owner, and the batch carries span.
	Pull(ctx context.Context, client *http.Client, owner model.Owner, span model.Span) (model.Batch, error)
}

// Uploader is a source that also reads a file the patient exported by hand.
type Uploader interface {
	// Files describes the file Upload reads.
	Files() model.Files

	// Upload parses one file. The batch's span covers the days the file holds.
	Upload(body []byte, owner model.Owner) (model.Batch, error)
}

// Registry finds a source by name.
type Registry map[string]Source

// NewRegistry indexes sources by name.
func NewRegistry(sources ...Source) Registry {
	registry := Registry{}
	for _, s := range sources {
		registry[s.Name()] = s
	}
	return registry
}

// Infos describes every source, sorted by name.
func (r Registry) Infos() []model.SourceInfo {
	infos := []model.SourceInfo{}
	for _, src := range r {
		var files model.Files
		if uploader, ok := src.(Uploader); ok {
			files = uploader.Files()
		}
		infos = append(infos, model.SourceInfo{Name: src.Name(), Label: src.Label(), Linkable: src.OAuth().ClientID != "", Files: files, Sandbox: src.Sandbox()})
	}
	slices.SortFunc(infos, func(a, b model.SourceInfo) int { return cmp.Compare(a.Name, b.Name) })
	return infos
}

// Quiet strips the provider's reply from a sign-in error, because the reply can
// hold personal data and errors reach the log.
func Quiet(err error) error {
	var refused *oauth2.RetrieveError
	if errors.As(err, &refused) {
		refused.Body, refused.ErrorDescription = nil, ""
	}
	return err
}
