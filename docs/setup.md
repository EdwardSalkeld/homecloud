# Setting it up

## 1. Cloudflare

Create two R2 buckets, `homecloud-files` and `homecloud-shared`, both private.
`EdwardSalkeld/site-infra` declares them with these rules:

| Bucket | Rule |
| --- | --- |
| `homecloud-files` | CORS: origin `https://files.alcachofa.faith`, method `PUT`, headers `content-type` and `if-none-match` |
| `homecloud-shared` | Lifecycle: delete objects under `temp/` after 90 days |

Then create three tokens:

| Token | Permission | Kept in |
| --- | --- | --- |
| App | R2 Object Read & Write on both buckets | Lab's secrets store |
| Mirror | R2 Object Read only on `homecloud-files` | Lab's secrets store |
| Worker deploy | An account-owned custom token: Workers Admin on the account, and Workers Routes Edit on `salkeld.net` | This repository's `cloudflare` environment, as `CLOUDFLARE_API_TOKEN` and `CLOUDFLARE_ACCOUNT_ID` |

Do not use Cloudflare's "Edit Cloudflare Workers" template for the last one: it
can also read and delete everything in R2. Restrict the `cloudflare` environment
to the `main` branch, so that no other branch's workflow can read the token.

Only Workers Admin can create a Worker. After the first deploy, replace it with
Workers Editor on `homecloud-share` alone, which is enough for later deploys.
Keep Workers Routes Edit if the Worker's address might change. See Cloudflare's
[Workers roles](https://developers.cloudflare.com/workers/authorization/workers/).

## 2. App

The app reads its settings from the environment:

| Variable | Meaning | Default |
| --- | --- | --- |
| `HOMECLOUD_DATABASE_URL` | Postgres connection. The role must own its database | |
| `HOMECLOUD_LISTEN_ADDR` | Where to listen | `127.0.0.1:8084` |
| `HOMECLOUD_ORIGIN` | The app's public address. Passkeys are bound to its hostname | |
| `HOMECLOUD_SHARE_ORIGIN` | The Worker's address | |
| `HOMECLOUD_S3_ENDPOINT` | `https://<account ID>.r2.cloudflarestorage.com` | |
| `HOMECLOUD_S3_ACCESS_KEY_ID`, `HOMECLOUD_S3_SECRET_ACCESS_KEY` | The app token's S3 credentials | |
| `HOMECLOUD_S3_REGION` | | `auto` |
| `HOMECLOUD_FILES_BUCKET`, `HOMECLOUD_SHARED_BUCKET` | | `homecloud-files`, `homecloud-shared` |
| `HOMECLOUD_MAX_FILE_BYTES` | Largest upload | `100000000` |

It must sit behind an HTTPS proxy on the same machine that sets `X-Real-IP`,
which the login rate limit uses. Migrations run when it starts.

Files sent from a phone pass through the proxy, so it has to accept a body a
little larger than `HOMECLOUD_MAX_FILE_BYTES` and wait while the app stores it.
For nginx, that is `client_max_body_size 101m` and `proxy_read_timeout 15m` on
`/api/inbox`.

Check the token and buckets with `homecloud check-storage`. It also confirms that
the service applies file names, sizes and link expiry. It does not test CORS, which only a browser upload exercises.

## 3. First passkey

Run `homecloud enrol` on the host and open the link it prints within 15 minutes.
Register a second passkey under Settings.

The same command is the way back in after losing every passkey.

## 4. iPhone

Open Settings on the phone, choose Add iPhone, and follow the steps to make the
shortcut.

## 5. Worker

Run the Deploy Worker workflow, which also runs when `worker/` changes on
`main`. The first deploy creates the DNS record and certificate for
`share.salkeld.net`.

## Restoring from backup

Contents are stored by ID, and only Postgres knows their names, so a restore
needs both the database dump and the mirrored bucket. Restore the database, copy
the mirror's `current` directory back into `homecloud-files`, and start the app. Links to files do not
survive: revoke them and create new ones.
