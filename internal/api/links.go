package api

import (
	"context"
	"crypto/subtle"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/oauth2"

	"afterdose/internal/model"
	"afterdose/internal/source"
	"afterdose/internal/store"
)

// source finds the source named in the path.
func (a *app) source(r *http.Request) (source.Source, error) {
	src, ok := a.Sources[r.PathValue("source")]
	if !ok {
		return nil, fmt.Errorf("%w: unknown source", store.ErrNotFound)
	}
	return src, nil
}

const (
	// stateCookie holds the state of the sign-in this browser started.
	stateCookie = "link_state"

	// signInTime is how long a patient has to finish a sign-in.
	signInTime = 15 * time.Minute
)

// signIn answers with a source's sign-in page and remembers the state in this
// browser. The callback needs both, so nobody can finish a sign-in someone else started.
type signIn struct {
	page   model.AuthURL
	state  string
	secure bool
}

func (s signIn) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: stateCookie, Value: s.state, Path: "/api/v1/links/", MaxAge: int(signInTime.Seconds()),
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode})
	writeJSON(w, http.StatusOK, s.page)
}

func (a *app) startLink(r *http.Request, user model.User) (signIn, error) {
	id, err := a.ownAccess(r, user, "link")
	if err != nil {
		return signIn{}, err
	}
	src, err := a.source(r)
	if err != nil {
		return signIn{}, err
	}
	body, err := decode[model.Consent](r)
	if err != nil {
		return signIn{}, err
	}
	if !body.Consent {
		return signIn{}, fmt.Errorf("%w: consent is required", errBadRequest)
	}
	state, err := randomToken()
	if err != nil {
		return signIn{}, err
	}
	link := model.Link{PatientID: id, Source: src.Name(), Status: model.Pending, State: state, ConsentAt: time.Now()}
	if err := a.Store.StartLink(link); err != nil {
		return signIn{}, err
	}
	page := model.AuthURL{URL: src.OAuth().AuthCodeURL(state, oauth2.AccessTypeOffline)}
	return signIn{page: page, state: state, secure: a.Config.Secure()}, nil
}

func (a *app) callback(r *http.Request) (redirect, error) {
	src, err := a.source(r)
	if err != nil {
		return "", err
	}
	query := r.URL.Query()
	started, err := r.Cookie(stateCookie)
	if err != nil || subtle.ConstantTimeCompare([]byte(started.Value), []byte(query.Get("state"))) != 1 {
		return "", fmt.Errorf("%w: this sign-in was not started in this browser, or it took too long. Link the source again", errBadRequest)
	}
	link, err := a.Store.LinkByState(src.Name(), query.Get("state"))
	if err != nil {
		return "", err
	}

	// A running sync finishes first, so its older token cannot replace the new one.

	defer a.Syncer.Lock(link.PatientID, link.Source)()
	if link, err = a.Store.LinkByState(src.Name(), query.Get("state")); err != nil {
		return "", err
	}
	token, err := src.OAuth().Exchange(r.Context(), query.Get("code"))
	if err != nil {
		return "", fmt.Errorf("exchange %s code: %w", src.Name(), source.Quiet(err))
	}
	link.Token, link.Status, link.State, link.Error = token, model.Linked, "", ""
	if err := a.Store.SaveLink(&link); err != nil {
		return "", err
	}
	return redirect("/?" + url.Values{"linked": {src.Name()}}.Encode()), nil
}

func (a *app) deleteLink(r *http.Request, user model.User) (noContent, error) {
	id, err := a.ownAccess(r, user, "unlink")
	if err != nil {
		return noContent{}, err
	}
	src, err := a.source(r)
	if err != nil {
		return noContent{}, err
	}
	return noContent{}, a.Store.DeleteLink(id, src.Name())
}

// syncAll starts the nightly sync for a scheduler that knows the sync secret,
// and answers before it finishes, so no scheduler time limit cuts it short.
// A trigger while a sync runs starts nothing new.
func (a *app) syncAll(r *http.Request) (accepted, error) {
	given, want := []byte(r.Header.Get("X-Sync-Secret")), []byte(a.Config.SyncSecret)
	if len(want) == 0 || subtle.ConstantTimeCompare(given, want) != 1 {
		return accepted{}, fmt.Errorf("%w: wrong sync secret", errUnauthorized)
	}
	if a.syncing.CompareAndSwap(false, true) {
		go a.syncInBackground()
	}
	return accepted{}, nil
}

func (a *app) syncInBackground() {
	defer a.syncing.Store(false)
	if err := a.Syncer.All(context.Background()); err != nil {
		log.Printf("sync: %v", err)
	}
	log.Printf("sync: done")
}

// sources describes every source the app can pull or take uploads from.
func (a *app) sources(*http.Request, model.User) ([]model.SourceInfo, error) {
	return a.Sources.Infos(), nil
}
