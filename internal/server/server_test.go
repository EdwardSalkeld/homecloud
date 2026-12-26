package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/EdwardSalkeld/homecloud/internal/auth"
	"github.com/EdwardSalkeld/homecloud/internal/library"
	"github.com/EdwardSalkeld/homecloud/internal/server"
	"github.com/EdwardSalkeld/homecloud/internal/testenv"
)

func newServer(t *testing.T) (http.Handler, *auth.Auth) {
	cfg, db, store := testenv.New(t)
	passkeys, err := auth.New(db, cfg.Origin)
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{
		"index.html":    {Data: []byte("<title>Homecloud</title>")},
		"assets/app.js": {Data: []byte("export {}")},
	}
	return server.New(cfg, db, passkeys, library.New(db, store, cfg.MaxFileBytes), ui), passkeys
}

func do(handler http.Handler, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, testenv.Origin+path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestEverythingPrivateNeedsLogin(t *testing.T) {
	handler, _ := newServer(t)
	const id = "/6f0c5a5e-0000-4000-8000-000000000000"
	for _, route := range []string{
		"GET /api/session", "POST /api/auth/logout",
		"GET /api/passkeys", "POST /api/passkeys/begin", "POST /api/passkeys/finish", "DELETE /api/passkeys/x",
		"GET /api/sessions", "DELETE /api/sessions/x",
		"GET /api/files", "GET /api/search", "GET /api/trash", "GET /api/folders",
		"GET /api/folders/recent", "POST /api/files/move", "POST /api/folders/move", "POST /api/folders/delete",
		"POST /api/uploads", "POST /api/uploads" + id + "/finish",
		"GET /api/files" + id, "GET /api/files" + id + "/text", "GET /api/files" + id + "/download", "GET /api/files" + id + "/view", "PATCH /api/files" + id, "DELETE /api/files" + id,
		"POST /api/files" + id + "/restore", "DELETE /api/trash" + id,
		"POST /api/files" + id + "/shares", "GET /api/shares", "DELETE /api/shares/x",
		"GET /api/reads", "GET /api/reads" + id, "POST /api/reads" + id + "/approve", "POST /api/reads" + id + "/dismiss", "POST /api/reads" + id + "/end",
		"GET /api/read-log", "GET /api/hidden-folders", "POST /api/hidden-folders", "GET /api/suggestions",
		"GET /api/devices", "POST /api/devices", "DELETE /api/devices" + id,
	} {
		method, path, _ := strings.Cut(route, " ")
		for _, headers := range [][]string{nil, {"Cookie", "__Host-homecloud-session=guess"}} {
			if response := do(handler, method, path, "{}", headers...); response.Code != http.StatusUnauthorized {
				t.Errorf("%s gave %d without a login", route, response.Code)
			}
		}
	}
}

func TestOtherSitesCannotMakeChanges(t *testing.T) {
	handler, _ := newServer(t)
	response := do(handler, "POST", "/api/auth/login/begin", "", "Sec-Fetch-Site", "cross-site")
	if response.Code != http.StatusForbidden {
		t.Errorf("cross-site request gave %d", response.Code)
	}
}

func TestEnrolmentNeedsTheLatestLink(t *testing.T) {
	handler, passkeys := newServer(t)
	link := func() string {
		link, err := passkeys.Enrol(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		_, token, _ := strings.Cut(link, "#")
		return `{"token":"` + token + `"}`
	}
	first, second := link(), link()
	for body, want := range map[string]int{
		`{}`:               http.StatusForbidden,
		`{"token":"nope"}`: http.StatusForbidden,
		first:              http.StatusForbidden,
		second:             http.StatusOK,
	} {
		if response := do(handler, "POST", "/api/auth/enrol/begin", body); response.Code != want {
			t.Errorf("enrolment with %s gave %d, want %d", body, response.Code, want)
		}
	}
}

func TestLoginIsRateLimited(t *testing.T) {
	handler, _ := newServer(t)
	attempt := func(client string) int {
		request := httptest.NewRequest("POST", testenv.Origin+"/api/auth/login/begin", nil)
		request.RemoteAddr = "127.0.0.1:1234"
		request.Header.Set("X-Real-IP", client)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response.Code
	}
	limited := false
	for range 20 {
		limited = attempt("192.0.2.1") == http.StatusTooManyRequests || limited
	}
	if !limited {
		t.Error("20 attempts at once were all allowed")
	}
	if code := attempt("192.0.2.2"); code != http.StatusOK {
		t.Errorf("another address got %d", code)
	}
}

func TestUI(t *testing.T) {
	handler, _ := newServer(t)
	for path, want := range map[string]int{
		"/": 200, "/links": 200, "/enrol": 200, "/assets/app.js": 200, "/assets/gone.js": 404, "/api/unknown": 404, "/healthz": 200,
	} {
		response := do(handler, "GET", path, "")
		if response.Code != want {
			t.Errorf("%s gave %d, want %d", path, response.Code, want)
		}
		if policy := response.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "script-src 'self'") {
			t.Errorf("%s has policy %q", path, policy)
		}
	}
	if response := do(handler, "POST", "/", ""); response.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST to a page gave %d", response.Code)
	}
}
