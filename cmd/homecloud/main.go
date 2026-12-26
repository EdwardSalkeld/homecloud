package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/EdwardSalkeld/homecloud/internal/auth"
	"github.com/EdwardSalkeld/homecloud/internal/config"
	"github.com/EdwardSalkeld/homecloud/internal/database"
	"github.com/EdwardSalkeld/homecloud/internal/library"
	"github.com/EdwardSalkeld/homecloud/internal/server"
	"github.com/EdwardSalkeld/homecloud/internal/storage"
	"github.com/EdwardSalkeld/homecloud/web"
)

const usage = `Usage: homecloud <command>

  serve                 run the web app
  enrol                 print a one-time link that registers a passkey
  create-agent <name>   print a token that can add files, see the names of others,
                        and ask to share or read them. It replaces any earlier
                        token for that name
  check-storage         try every storage operation the app needs
`

const tidyInterval = 5 * time.Minute

func main() {
	arguments := 2
	if len(os.Args) > 1 && os.Args[1] == "create-agent" {
		arguments = 3
	}
	if len(os.Args) != arguments {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1], os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "homecloud:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, command string, arguments []string) error {
	switch command {
	case "serve", "enrol", "create-agent", "check-storage":
	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown command %q", command)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	store := storage.New(cfg.S3)
	if command == "check-storage" {
		ctx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		if err := store.Check(ctx); err != nil {
			return err
		}
		fmt.Println("Storage works: upload, download, share copy and delete all succeeded.")
		return nil
	}

	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	passkeys, err := auth.New(db, cfg.Origin)
	if err != nil {
		return err
	}
	if command == "enrol" {
		link, err := passkeys.Enrol(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("Open this link within 15 minutes to register a passkey. It works once.\n\n%s\n", link)
		return nil
	}
	if command == "create-agent" {
		token, err := passkeys.CreateAgent(ctx, arguments[0])
		if err != nil {
			return err
		}
		// Alone on standard output, so that it can be piped into a secret store.
		fmt.Println(token)
		return nil
	}

	files := library.New(db, store, cfg.MaxFileBytes)
	go tidy(ctx, passkeys, files)
	return serve(ctx, &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           server.New(cfg, db, passkeys, files, web.Files()),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// Long enough to delete a folder of many files.
		WriteTimeout: 5 * time.Minute,
		IdleTimeout:  2 * time.Minute,
	})
}

func serve(ctx context.Context, httpServer *http.Server) error {
	failed := make(chan error, 1)
	go func() { failed <- httpServer.ListenAndServe() }()
	slog.Info("listening", "address", httpServer.Addr)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("shut down: %w", err)
	}
	return nil
}

func tidy(ctx context.Context, passkeys *auth.Auth, files *library.Library) {
	ticker := time.NewTicker(tidyInterval)
	defer ticker.Stop()
	for {
		if err := errors.Join(files.Tidy(ctx), passkeys.Tidy(ctx)); err != nil && ctx.Err() == nil {
			slog.Error("tidying failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
