// Package api serves the JSON API under /api/v1 and the built web client everywhere else.
//
// Every route is a typed function wrapped by handle or public. The wrappers
// authenticate, write the JSON body, and turn errors into statuses through
// one lookup table.
package api

import (
	"io/fs"
	"net/http"
	"sync"
	"sync/atomic"

	"afterdose/internal/config"
	"afterdose/internal/source"
	"afterdose/internal/store"
	"afterdose/internal/syncer"
	"afterdose/web"
)

// Deps is everything the API needs.
type Deps struct {
	Store   *store.Store
	Sources source.Registry
	Syncer  syncer.Syncer
	Config  config.Config
}

// app holds the dependencies every handler reads.
type app struct {
	Deps

	// syncing is set while a nightly sync runs in the background.
	syncing atomic.Bool

	// logins counts wrong passwords.
	logins throttle

	// reading is held while an uploaded file is read.
	reading sync.Mutex
}

// New builds the handler for the whole app.
func New(d Deps) http.Handler {
	a := &app{Deps: d, logins: newThrottle()}
	routes := map[string]http.HandlerFunc{
		"POST /api/v1/auth/login":                      public(a.login),
		"POST /api/v1/auth/logout":                     handle(a, a.logout),
		"GET /api/v1/me":                               handle(a, a.me),
		"GET /api/v1/sources":                          handle(a, a.sources),
		"GET /api/v1/patients":                         handle(a, a.patients),
		"GET /api/v1/patients/{id}":                    handle(a, a.patient),
		"GET /api/v1/patients/{id}/overlay":            handle(a, a.overlay),
		"POST /api/v1/patients/{id}/sync":              handle(a, a.syncPatient),
		"POST /api/v1/patients/{id}/links/{source}":    handle(a, a.startLink),
		"DELETE /api/v1/patients/{id}/links/{source}":  handle(a, a.deleteLink),
		"POST /api/v1/patients/{id}/uploads/{source}":  handle(a, a.upload),
		"POST /api/v1/patients/{id}/agents/{source}":   handle(a, a.createAgentKey),
		"DELETE /api/v1/patients/{id}/agents/{source}": handle(a, a.deleteAgentKey),
		"PUT /api/v1/patients/{id}/pen":                handle(a, a.setPen),
		"PUT /api/v1/patients/{id}/doses/insulin":      handle(a, a.chooseInsulin),
		"GET /api/v1/insulins":                         handle(a, a.insulins),
		"POST /api/v1/agent/uploads":                   public(a.agentUpload),
		"POST /api/v1/agent/notes":                     public(a.agentNotes),
		"GET /api/v1/links/{source}/callback":          public(a.callback),
		"POST /api/v1/sync":                            public(a.syncAll),
		"/api/":                                        public(notFound),
		"/":                                            spa(dist()),
	}
	mux := http.NewServeMux()
	for pattern, h := range routes {
		mux.Handle(pattern, h)
	}
	return withHeaders(mux, d.Config.Secure())
}

// dist is the embedded web build.
func dist() fs.FS {
	sub, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}

// notFound answers API paths no route matches.
func notFound(*http.Request) (noContent, error) {
	return noContent{}, store.ErrNotFound
}
