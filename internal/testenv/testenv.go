// Package testenv gives each test its own database, on the services that
// scripts/with-services starts.
package testenv

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/EdwardSalkeld/homecloud/internal/config"
	"github.com/EdwardSalkeld/homecloud/internal/database"
	"github.com/EdwardSalkeld/homecloud/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const Origin = "https://files.example.test"

func New(t *testing.T) (config.Config, *pgxpool.Pool, *storage.Storage) {
	t.Helper()
	server := os.Getenv("HOMECLOUD_DATABASE_URL")
	if server == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("run the tests through scripts/with-services")
		}
		t.Skip("needs scripts/with-services")
	}
	t.Setenv("HOMECLOUD_ORIGIN", Origin)
	t.Setenv("HOMECLOUD_SHARE_ORIGIN", "https://share.example.test")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	admin, err := pgx.Connect(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	name := "test_" + strings.ToLower(rand.Text())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	address, err := url.Parse(server)
	if err != nil {
		t.Fatal(err)
	}
	address.Path = "/" + name
	db, err := database.Open(ctx, address.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		admin.Exec(ctx, "DROP DATABASE "+name)
		admin.Close(ctx)
	})
	return cfg, db, storage.New(cfg.S3)
}
