package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"

	"afterdose/internal/model"
	"afterdose/internal/store"
)

var (
	errUnauthorized = errors.New("unauthorized")
	errForbidden    = errors.New("forbidden")
	errBadRequest   = errors.New("bad request")
	errTooMany      = errors.New("too many wrong passwords")
)

// statuses maps each known error to its HTTP status. Anything else is 500.
var statuses = []struct {
	err    error
	status int
}{
	{store.ErrNotFound, http.StatusNotFound},
	{errUnauthorized, http.StatusUnauthorized},
	{errForbidden, http.StatusForbidden},
	{errBadRequest, http.StatusBadRequest},
	{errTooMany, http.StatusTooManyRequests},
}

// maxBody caps a request body.
const maxBody = 1 << 20

// noContent answers 204.
type noContent struct{}

func (noContent) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

// accepted answers 202 for work that goes on after the response.
type accepted struct{}

func (accepted) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusAccepted)
}

// redirect sends the browser to a path.
type redirect string

func (to redirect) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, string(to), http.StatusFound)
}

// public wraps a route that needs no session.
func public[T any](fn func(r *http.Request) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(r)
		respond(w, r, v, err)
	}
}

// handle wraps a route that needs a signed-in user.
func handle[T any](a *app, fn func(r *http.Request, user model.User) (T, error)) http.HandlerFunc {
	return public(func(r *http.Request) (T, error) {
		user, err := a.authenticate(r)
		if err != nil {
			var zero T
			return zero, err
		}
		return fn(r, user)
	})
}

// respond writes err, or v as JSON unless v writes itself.
func respond(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		writeError(w, r, err)
		return
	}
	if h, ok := v.(http.Handler); ok {
		h.ServeHTTP(w, r)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		log.Printf("api: encode response: %v", err)
		status, body = http.StatusInternalServerError, []byte(`{"error":"internal error"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		log.Printf("api: write response: %v", err)
	}
}

// writeError sends known errors as they are and hides the rest behind a generic message.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	status, message := http.StatusInternalServerError, "internal error"
	for _, known := range statuses {
		if errors.Is(err, known.err) {
			status, message = known.status, err.Error()
			break
		}
	}
	if status == http.StatusInternalServerError {
		log.Printf("api: %s %s: %v", r.Method, r.URL.Path, err)
	}
	writeJSON(w, status, map[string]string{"error": message})
}

// decode reads a JSON body into T.
func decode[T any](r *http.Request) (T, error) {
	var v T
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(&v); err != nil {
		return v, fmt.Errorf("%w: invalid JSON body", errBadRequest)
	}
	return v, nil
}
