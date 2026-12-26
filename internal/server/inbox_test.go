package server_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

func form(t *testing.T, files ...string) (body, contentType string) {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	if err := writer.WriteField("comment", "ignored"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(files); i += 2 {
		part, err := writer.CreateFormFile("file", files[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(files[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.String(), writer.FormDataContentType()
}

func TestSendToInbox(t *testing.T) {
	t.Setenv("HOMECLOUD_MAX_FILE_BYTES", "100000")
	handler, passkeys := newServer(t)
	token, err := passkeys.AddDevice(t.Context(), "Phone")
	if err != nil {
		t.Fatal(err)
	}
	full, contentType := form(t, "café.pdf", strings.Repeat("x", 90_000))
	several, severalType := form(t, "a.txt", "a", "b.txt", "b")
	nothing, nothingType := form(t)
	big, bigType := form(t, "big.bin", strings.Repeat("x", 100_001))
	huge, hugeType := form(t, "huge.bin", strings.Repeat("x", 300_000))
	mixed, mixedType := form(t, "fits.txt", "a", "big.bin", strings.Repeat("x", 100_001))
	for _, test := range []struct {
		body, contentType string
		status            int
		reply             string
	}{
		{full, contentType, 200, "Added to Inbox: café.pdf"},
		{full, contentType, 200, "Added to Inbox: café (2).pdf"},
		{several, severalType, 200, "Added 2 files to Inbox"},
		{nothing, nothingType, 400, "Not added: There was no file"},
		{full[:len(full)/2], contentType, 400, "Not added: The file didn't arrive in full."},
		{"{}", "application/json", 400, "Not added: The request has to be a form"},
		{big, bigType, 400, "Not added: Files can be up to"},
		{huge, hugeType, 413, "Not added: That's too big."},
		{mixed, mixedType, 400, "Added to Inbox: fits.txt. Another wasn't: Files can be up to"},
	} {
		response := do(handler, "POST", "/api/inbox", test.body, "Authorization", "Bearer "+token, "Content-Type", test.contentType)
		if response.Code != test.status || !strings.HasPrefix(response.Body.String(), test.reply) {
			t.Errorf("got %d %q, want %d %q", response.Code, response.Body, test.status, test.reply)
		}
	}
}

func TestDeviceTokenOnlyAddsToInbox(t *testing.T) {
	handler, passkeys := newServer(t)
	device, err := passkeys.AddDevice(t.Context(), "Phone")
	if err != nil {
		t.Fatal(err)
	}
	agent, err := passkeys.CreateAgent(t.Context(), "Billy")
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{
		"GET /api/files", "GET /api/search", "GET /api/devices", "POST /api/uploads", "GET /api/files" + someID + "/view",
		"GET /api/agent/requests", "POST /api/agent/uploads", "GET /api/agent/pastes" + someID,
	} {
		method, path, _ := strings.Cut(route, " ")
		for _, headers := range [][]string{{"Authorization", "Bearer " + device}, {"Cookie", "__Host-homecloud-session=" + device}} {
			if response := do(handler, method, path, "{}", headers...); response.Code != http.StatusUnauthorized {
				t.Errorf("%s gave %d to a device", route, response.Code)
			}
		}
	}
	body, contentType := form(t, "a.txt", "a")
	try := func(headers ...string) int {
		return do(handler, "POST", "/api/inbox", body, append(headers, "Content-Type", contentType)...).Code
	}
	for _, headers := range [][]string{nil, {"Authorization", "Bearer "}, {"Authorization", "Bearer " + agent}} {
		if code := try(headers...); code != http.StatusUnauthorized {
			t.Errorf("adding with %v gave %d", headers, code)
		}
	}
	devices, err := passkeys.Devices(t.Context())
	if err != nil || len(devices) != 1 {
		t.Fatalf("devices are %v, %v", devices, err)
	}
	if err := passkeys.RemoveDevice(t.Context(), devices[0].ID); err != nil {
		t.Fatal(err)
	}
	if code := try("Authorization", "Bearer "+device); code != http.StatusUnauthorized {
		t.Errorf("a removed device got %d", code)
	}
}
