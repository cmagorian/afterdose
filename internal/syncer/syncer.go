// Package syncer refreshes each link's token and pulls its source into the store.
//
// Every link goes through the same steps. A failed link is marked broken and
// the sync moves on to the next one.
package syncer

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"afterdose/internal/model"
	"afterdose/internal/source"
	"afterdose/internal/store"
	"afterdose/internal/wall"
)

const (
	day = 24 * time.Hour

	// piece is the longest span one Pull asks for.
	piece = 28 * day
)

// Syncer pulls every linked source into the store.
type Syncer struct {
	Store    *store.Store
	Sources  source.Registry
	Overlap  time.Duration
	Backfill time.Duration

	// locks holds one mutex for each link that has been used.
	locks *sync.Map
}

// New builds a syncer.
func New(st *store.Store, sources source.Registry, overlap, backfill time.Duration) Syncer {
	return Syncer{Store: st, Sources: sources, Overlap: overlap, Backfill: backfill, locks: &sync.Map{}}
}

// Lock waits until nothing else is using a link and returns the function that
// lets it go. Two users of one link would spend the same single-use token.
func (s Syncer) Lock(patientID uint, source string) (unlock func()) {
	lock, _ := s.locks.LoadOrStore(model.Owner{PatientID: patientID, Source: source}, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	return lock.(*sync.Mutex).Unlock
}

// All syncs every active link.
func (s Syncer) All(ctx context.Context) error {
	links, err := s.Store.ActiveLinks()
	if err != nil {
		return err
	}
	return s.each(ctx, links)
}

// Patient syncs one patient's active links.
func (s Syncer) Patient(ctx context.Context, patientID uint) error {
	links, err := s.Store.PatientActiveLinks(patientID)
	if err != nil {
		return err
	}
	return s.each(ctx, links)
}

// each syncs every link and joins their failures.
func (s Syncer) each(ctx context.Context, links []model.Link) error {
	var errs error
	for _, link := range links {
		errs = errors.Join(errs, s.one(ctx, link))
	}
	return errs
}

// one syncs a link. On failure it marks the link broken with a reason a person
// can read, and returns the full error for the server log.
func (s Syncer) one(ctx context.Context, link model.Link) error {
	defer s.Lock(link.PatientID, link.Source)()

	// The link may have changed while this sync waited.

	link, err := s.Store.Link(link.PatientID, link.Source)
	if err != nil {
		return fmt.Errorf("sync: read link: %w", err)
	}
	err = s.sync(ctx, &link)
	if err == nil {
		return nil
	}
	link.Status, link.Error = model.Broken, reason(err)
	return errors.Join(fmt.Errorf("sync link %d (%s): %w", link.ID, link.Source, err), s.Store.SaveLink(&link))
}

// failure matches a kind of error to the message a user sees.
type failure struct {
	match   func(error) bool
	message string
}

// failures are tried in order, and the last matches everything. The raw error
// stays out of the link, because it can carry the provider's response body.
var failures = []failure{
	{is[*oauth2.RetrieveError], "Sign-in expired or was revoked. Link this source again."},
	{func(err error) bool { return errors.Is(err, context.DeadlineExceeded) }, "The source took too long to answer. The next sync tries again."},
	{func(error) bool { return true }, "Sync failed. The server log has the details."},
}

func reason(err error) string {
	i := slices.IndexFunc(failures, func(f failure) bool { return f.match(err) })
	return failures[i].message
}

// is reports whether err wraps an error of type T.
func is[T error](err error) bool {
	var target T
	return errors.As(err, &target)
}

// sync refreshes the link's token, then pulls its span piece by piece.
func (s Syncer) sync(ctx context.Context, link *model.Link) error {
	src, err := s.source(link.Source)
	if err != nil {
		return err
	}
	token, err := s.refresh(ctx, src, link)
	if err != nil {
		return err
	}
	client := oauth2.NewClient(ctx, oauth2.StaticTokenSource(token))
	for _, span := range s.span(link.DataThrough).Split(piece) {
		if err := s.pull(ctx, src, client, link, span); err != nil {
			return err
		}
	}
	return nil
}

// source finds the link's source in the registry.
func (s Syncer) source(name string) (source.Source, error) {
	src, ok := s.Sources[name]
	if !ok {
		return nil, fmt.Errorf("unknown source %q", name)
	}
	return src, nil
}

// refresh gets a current token and saves it before anything else runs,
// because a rotated refresh token is single-use.
func (s Syncer) refresh(ctx context.Context, src source.Source, link *model.Link) (*oauth2.Token, error) {
	token, err := src.OAuth().TokenSource(ctx, link.Token).Token()
	if err != nil {
		return nil, source.Quiet(err)
	}
	link.Token = token
	return token, s.Store.SaveLink(link)
}

// span runs from the start of the day Overlap before dataThrough, but no
// further back than Backfill, to the start of tomorrow in wall-clock time.
// The extra day covers a server whose time zone runs behind the phone's.
func (s Syncer) span(dataThrough time.Time) model.Span {
	to := wall.Of(time.Now()).Truncate(day).Add(day)
	from := model.Later(dataThrough.Add(-s.Overlap), to.Add(-s.Backfill))
	return model.Span{From: from.Truncate(day), To: to}
}

// pull fetches one span and saves it with the updated link.
func (s Syncer) pull(ctx context.Context, src source.Source, client *http.Client, link *model.Link, span model.Span) error {
	owner := model.Owner{PatientID: link.PatientID, Source: link.Source}
	batch, err := src.Pull(ctx, client, owner, span)
	if err != nil {
		return err
	}
	link.DataThrough = model.Later(link.DataThrough, batch.Latest())
	link.LastSyncAt = time.Now()
	link.Status = model.Linked
	link.Error = ""
	return s.Store.SaveBatch(link, batch)
}
