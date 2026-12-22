# homecloud

A personal file store: upload on one device, download on another, and share
files by expiring public links. Built for one user.

- [Design](docs/design.md): how it works and why.
- [Setting it up](docs/setup.md): Cloudflare, configuration, the first passkey
  and restoring from backup.

| Directory | Holds |
| --- | --- |
| `cmd/`, `internal/` | The Go API |
| `web/` | The React UI, built into the Go binary |
| `worker/` | The Cloudflare Worker behind public links |
| `e2e/` | Browser tests, with a virtual passkey |

## Development

`nix develop` provides the tools. `scripts/with-services` runs a command with a
throwaway Postgres and S3 server.

```sh
(cd web && npm ci && npm run build)
scripts/with-services go test ./...

go build ./cmd/homecloud
(cd e2e && npm ci && ../scripts/with-services npm test)

(cd worker && npm ci && npm run check && npm test)
```

To use the app locally, start a shell with services in it:

```sh
export HOMECLOUD_ORIGIN=http://localhost:8084 HOMECLOUD_SHARE_ORIGIN=http://localhost:8787
scripts/with-services bash
./homecloud serve &
./homecloud enrol
```

After changing `web/package-lock.json` or `go.sum`, update the matching hash in
`flake.nix`. `nix build` prints the new one.
