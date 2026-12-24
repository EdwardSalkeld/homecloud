package storage

import (
	"strings"
	"testing"
	"time"

	"github.com/EdwardSalkeld/homecloud/internal/config"
)

func TestConnectionErrorsHideLinkTokens(t *testing.T) {
	store := New(config.S3{
		Endpoint: "http://127.0.0.1:1", Region: "auto", FilesBucket: "files", SharedBucket: "shared",
		AccessKeyID: "id", SecretAccessKey: "secret",
	})
	expires := time.Now().Add(time.Hour)
	for name, err := range map[string]error{
		"revoke": store.Unshare(t.Context(), "SECRETTOKEN", &expires),
		"share":  store.Share(t.Context(), "file", "SECRETTOKEN", "a.txt", "", "text/plain", &expires),
	} {
		if err == nil || strings.Contains(err.Error(), "SECRETTOKEN") || !strings.Contains(err.Error(), "refused") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
