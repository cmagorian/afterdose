package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"afterdose/internal/model"
)

// client calls the app's JSON API as one signed-in user.
type client struct {
	base  string
	token string
	user  model.User
}

// account is a user the tests sign in as.
type account struct {
	email    string
	password string
}

// signIn logs in and returns a client for that user.
func signIn(t *testing.T, base string, a account) client {
	t.Helper()
	anon := client{base: base}
	login := call[model.Login](t, anon, http.MethodPost, "/auth/login", model.Credentials{Email: a.email, Password: a.password}, http.StatusOK)
	return client{base: base, token: login.Token, user: login.User}
}

// call sends one request to /api/v1, checks the status, and decodes the JSON body into T.
func call[T any](t *testing.T, c client, method, path string, body any, want int) T {
	t.Helper()
	var out T
	resp := send(t, c, method, path, body, nil)
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, resp.StatusCode, want, data)
	}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &out); err != nil {
			t.Fatalf("%s %s: decode: %v", method, path, err)
		}
	}
	return out
}

// send builds and sends one request to /api/v1 with the client's token and extra headers.
func send(t *testing.T, c client, method, path string, body any, header http.Header) *http.Response {
	t.Helper()
	data, contentType, err := encode(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(method, c.base+"/api/v1"+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header = header.Clone()
	if req.Header == nil {
		req.Header = http.Header{}
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp
}

// encode turns a body into bytes and a content type. A []byte is a file and goes as it is.
func encode(body any) ([]byte, string, error) {
	if file, ok := body.([]byte); ok {
		return file, "text/csv", nil
	}
	data, err := json.Marshal(body)
	return data, "application/json", err
}

// status sends one request and returns only its status code.
func status(t *testing.T, c client, method, path string, header http.Header) int {
	t.Helper()
	resp := send(t, c, method, path, nil, header)
	resp.Body.Close()
	return resp.StatusCode
}
