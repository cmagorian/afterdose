package api

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"afterdose/internal/model"
	"afterdose/internal/store"
)

// sessionTTL is how long a login lasts.
const sessionTTL = 30 * 24 * time.Hour

// dummyHash stands in for a missing user, so unknown emails take as long as wrong passwords.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("unused"), bcrypt.DefaultCost)

// minPassword is the shortest password a new user can have.
const minPassword = 12

// HashPassword returns the bcrypt hash of password.
func HashPassword(password string) (string, error) {
	if len(password) < minPassword {
		return "", fmt.Errorf("api: the password needs at least %d characters", minPassword)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func (a *app) login(r *http.Request) (model.Login, error) {
	creds, err := decode[model.Credentials](r)
	if err != nil {
		return model.Login{}, err
	}
	who, now := hashToken(creds.Email), time.Now()
	if !a.logins.allow(who, now) {
		return model.Login{}, fmt.Errorf("%w: wait 15 minutes and try again", errTooMany)
	}
	user, err := a.Store.UserByEmail(creds.Email)
	hash := cmp.Or(user.PasswordHash, string(dummyHash))
	defer a.logins.hash()()
	if errors.Join(err, bcrypt.CompareHashAndPassword([]byte(hash), []byte(creds.Password))) != nil {
		return model.Login{}, fmt.Errorf("%w: wrong email or password", errUnauthorized)
	}
	a.logins.clear(who)
	token, err := randomToken()
	if err != nil {
		return model.Login{}, err
	}
	sess := model.Session{UserID: user.ID, TokenHash: hashToken(token), ExpiresAt: time.Now().Add(sessionTTL)}
	return model.Login{Token: token, Session: sess, User: user}, a.Store.CreateSession(&sess)
}

func (a *app) logout(r *http.Request, _ model.User) (noContent, error) {
	hash, err := bearerHash(r)
	if err != nil {
		return noContent{}, err
	}
	return noContent{}, a.Store.DeleteSession(hash)
}

func (a *app) me(_ *http.Request, user model.User) (model.User, error) {
	return user, nil
}

// authenticate returns the user behind the request's bearer token.
func (a *app) authenticate(r *http.Request) (model.User, error) {
	hash, err := bearerHash(r)
	if err != nil {
		return model.User{}, err
	}
	user, err := a.Store.SessionUser(hash, time.Now())
	if errors.Is(err, store.ErrNotFound) {
		return user, fmt.Errorf("%w: session expired or unknown", errUnauthorized)
	}
	return user, err
}

// bearerHash returns the hash of the request's bearer token.
func bearerHash(r *http.Request) (string, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		return "", fmt.Errorf("%w: missing bearer token", errUnauthorized)
	}
	return hashToken(token), nil
}

// randomToken returns 32 random bytes, base64url encoded.
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// hashToken is what the store keeps in place of a token.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
