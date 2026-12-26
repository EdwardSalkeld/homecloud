package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/EdwardSalkeld/homecloud/internal/testenv"
)

const someID = "/6f0c5a5e-0000-4000-8000-000000000000"

func TestAgentTokenOnlyWorksOnAgentRoutes(t *testing.T) {
	handler, passkeys := newServer(t)
	token, err := passkeys.CreateAgent(t.Context(), "Billy")
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{
		"GET /api/session", "GET /api/passkeys", "POST /api/passkeys/begin", "GET /api/sessions",
		"GET /api/files", "GET /api/search", "GET /api/trash", "GET /api/folders", "POST /api/uploads",
		"GET /api/files" + someID, "GET /api/files" + someID + "/text", "GET /api/files" + someID + "/download", "PATCH /api/files" + someID, "DELETE /api/files" + someID,
		"POST /api/files" + someID + "/shares", "GET /api/shares", "DELETE /api/shares/x", "GET /api/share-log",
		"GET /api/requests", "GET /api/requests" + someID,
		"POST /api/requests" + someID + "/approve", "POST /api/requests" + someID + "/dismiss",
		"GET /api/agents", "DELETE /api/agents" + someID,
		"GET /api/reads", "GET /api/reads" + someID, "POST /api/reads" + someID + "/approve", "POST /api/reads" + someID + "/dismiss",
		"POST /api/reads" + someID + "/end", "GET /api/read-log", "GET /api/hidden-folders", "POST /api/hidden-folders", "GET /api/suggestions",
	} {
		method, path, _ := strings.Cut(route, " ")
		for _, headers := range [][]string{
			{"Authorization", "Bearer " + token},
			{"Cookie", "__Host-homecloud-session=" + token},
		} {
			if response := do(handler, method, path, "{}", headers...); response.Code != http.StatusUnauthorized {
				t.Errorf("%s gave %d to an agent", route, response.Code)
			}
		}
	}
	for _, route := range []string{
		"POST /api/agent/uploads", "POST /api/agent/uploads" + someID + "/finish",
		"POST /api/agent/files" + someID + "/requests", "POST /api/agent/pastes", "GET /api/agent/pastes" + someID,
		"GET /api/agent/files", "PUT /api/agent/files" + someID + "/suggestion", "POST /api/agent/reads", "GET /api/agent/reads",
		"GET /api/agent/reads" + someID, "DELETE /api/agent/reads" + someID, "GET /api/agent/reads" + someID + "/files" + someID,
		"GET /api/agent/requests", "GET /api/agent/requests" + someID, "DELETE /api/agent/requests" + someID,
	} {
		method, path, _ := strings.Cut(route, " ")
		for _, headers := range [][]string{nil, {"Authorization", "Bearer "}, {"Authorization", "Bearer guess"}} {
			if response := do(handler, method, path, "{}", headers...); response.Code != http.StatusUnauthorized {
				t.Errorf("%s gave %d without a valid token", route, response.Code)
			}
		}
	}
}

func TestAgentTokens(t *testing.T) {
	handler, passkeys := newServer(t)
	for _, label := range []string{"", "a/b", " Billy", "Billy\n", strings.Repeat("x", 51)} {
		if _, err := passkeys.CreateAgent(t.Context(), label); err == nil {
			t.Errorf("an agent can be called %q", label)
		}
	}
	create := func() string {
		token, err := passkeys.CreateAgent(t.Context(), "Billy")
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	try := func(token string) int {
		return do(handler, "GET", "/api/agent/requests", "", "Authorization", "Bearer "+token).Code
	}
	first, second := create(), create()
	if try(first) != http.StatusUnauthorized || try(second) != http.StatusOK {
		t.Error("a new token didn't replace the old one")
	}
	agents, err := passkeys.Agents(t.Context())
	if err != nil || len(agents) != 1 || agents[0].LastUsedAt == nil {
		t.Fatalf("agents are %+v, %v", agents, err)
	}
	if err := passkeys.RemoveAgent(t.Context(), agents[0].ID); err != nil {
		t.Fatal(err)
	}
	if try(second) != http.StatusUnauthorized {
		t.Error("a removed agent's token still works")
	}
}

func TestAgentUploadsIgnoreTheFolderAsked(t *testing.T) {
	handler, passkeys := newServer(t)
	token, err := passkeys.CreateAgent(t.Context(), "Billy")
	if err != nil {
		t.Fatal(err)
	}
	response := do(handler, "POST", "/api/agent/uploads",
		`{"name":"a.txt","size":1,"folder":"Private","on_conflict":"replace"}`, "Authorization", "Bearer "+token)
	var upload struct{ ID, URL string }
	if err := json.Unmarshal(response.Body.Bytes(), &upload); err != nil || response.Code != http.StatusOK {
		t.Fatalf("upload gave %d %s", response.Code, response.Body)
	}
	if !strings.HasPrefix(upload.URL, "http") || strings.HasPrefix(upload.URL, testenv.Origin) {
		t.Errorf("upload goes to %s", upload.URL)
	}
}
