// Package config reads homecloud's settings from the environment.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	DatabaseURL string
	ListenAddr  string
	// Origin is the app's public address. Passkeys are bound to its hostname.
	Origin string
	// ShareOrigin is where the share Worker answers.
	ShareOrigin  string
	MaxFileBytes int64
	S3           S3
}

type S3 struct {
	Endpoint        string
	Region          string
	FilesBucket     string
	SharedBucket    string
	AccessKeyID     string
	SecretAccessKey string
}

func Load() (Config, error) {
	cfg := Config{
		DatabaseURL:  os.Getenv("HOMECLOUD_DATABASE_URL"),
		ListenAddr:   envOr("HOMECLOUD_LISTEN_ADDR", "127.0.0.1:8084"),
		Origin:       strings.TrimSuffix(os.Getenv("HOMECLOUD_ORIGIN"), "/"),
		ShareOrigin:  strings.TrimSuffix(os.Getenv("HOMECLOUD_SHARE_ORIGIN"), "/"),
		MaxFileBytes: 100_000_000,
		S3: S3{
			Endpoint:        strings.TrimSuffix(os.Getenv("HOMECLOUD_S3_ENDPOINT"), "/"),
			Region:          envOr("HOMECLOUD_S3_REGION", "auto"),
			FilesBucket:     envOr("HOMECLOUD_FILES_BUCKET", "homecloud-files"),
			SharedBucket:    envOr("HOMECLOUD_SHARED_BUCKET", "homecloud-shared"),
			AccessKeyID:     os.Getenv("HOMECLOUD_S3_ACCESS_KEY_ID"),
			SecretAccessKey: os.Getenv("HOMECLOUD_S3_SECRET_ACCESS_KEY"),
		},
	}
	if raw := os.Getenv("HOMECLOUD_MAX_FILE_BYTES"); raw != "" {
		limit, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || limit <= 0 {
			return Config{}, errors.New("HOMECLOUD_MAX_FILE_BYTES must be a positive number of bytes")
		}
		cfg.MaxFileBytes = limit
	}
	return cfg, cfg.validate()
}

func (c Config) validate() error {
	var problems []error
	require := func(name, value string) {
		if value == "" {
			problems = append(problems, fmt.Errorf("%s is not set", name))
		}
	}
	requireOrigin := func(name, value string) {
		parsed, err := url.Parse(value)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" ||
			parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
			problems = append(problems, fmt.Errorf("%s must be an origin such as https://files.example.com", name))
		}
	}
	require("HOMECLOUD_DATABASE_URL", c.DatabaseURL)
	requireOrigin("HOMECLOUD_ORIGIN", c.Origin)
	requireOrigin("HOMECLOUD_SHARE_ORIGIN", c.ShareOrigin)
	requireOrigin("HOMECLOUD_S3_ENDPOINT", c.S3.Endpoint)
	require("HOMECLOUD_S3_ACCESS_KEY_ID", c.S3.AccessKeyID)
	require("HOMECLOUD_S3_SECRET_ACCESS_KEY", c.S3.SecretAccessKey)
	if c.S3.FilesBucket == c.S3.SharedBucket {
		problems = append(problems, errors.New("the files and shared buckets must be different"))
	}
	return errors.Join(problems...)
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
