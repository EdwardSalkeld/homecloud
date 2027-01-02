# Design

Homecloud is a personal file store for one user. It replaces a Dropbox
subscription for the case where a file is uploaded on one device and downloaded
on another, or shared with someone by link.

Status: in use. [Setting it up](setup.md) covers deployment.

## Goals

- Upload, search and download files from a browser, on a phone or a computer.
- Organise files in simple folders, with an inbox for those not sorted yet.
- Log in with passkeys only.
- Share a file by a public link that expires.

Expected size is a few GB, uploaded by hand a file or folder at a time. Files are limited to 100 MB
each.

## Not goals

- Syncing files to devices.
- More than one user, or sharing between accounts.
- Connecting to Dropbox. Its folders are uploaded from a computer instead.

## Overview

```mermaid
flowchart LR
  device["My devices"] -->|"list, search, log in"| app["App<br/>files.alcachofa.faith"]
  app --> db[("Postgres")]
  app -->|"sign URLs, copy shares"| files[("R2: files<br/>private")]
  device -->|"upload and download"| files
  files -->|"copy on share"| shared[("R2: shared")]
  visitor["Anyone with a link"] --> worker["Worker<br/>share.salkeld.net"]
  worker --> shared
```

The app handles metadata and permissions. File contents go directly between the
browser and Cloudflare R2. The exceptions are text and web pages opened in the
browser.

| Part | Technology | Runs on |
| --- | --- | --- |
| App | Go API serving a React UI | `partridge`, deployed by `EdwardSalkeld/lab` |
| Metadata | PostgreSQL | `partridge` |
| File contents | Cloudflare R2, two buckets | Cloudflare |
| Public links | Cloudflare Worker | Cloudflare |

## Files

### Data

| Table | Holds |
| --- | --- |
| `files` | Name, folder path, size, content type, note, status, and when it was changed, added, moved and deleted |
| `shares` | File, name, title, size, token, created time and expiry (empty means permanent) |
| `passkeys` | WebAuthn credentials and a label for each |
| `sessions` | Hashed session tokens, the passkey that started each, last use and expiry |
| `enrolments` | The hashed one-time link for registering a passkey |
| `inbox_devices` | A name and hashed token for each phone that can add to the inbox |
| `agents` | A name and hashed token for each program allowed in |
| `share_requests` | A file an agent wants shared, for how long, why, and the answer |
| `hidden_folders` | Folders agents cannot see into |
| `read_requests`, `read_request_files` | Files an agent wants to read, for how long, why, and the answer for each |
| `read_log` | Everything asked for, allowed and read by agents |
| `filing_suggestions` | Where an agent thinks a file in the inbox belongs |
| `share_log` | Everything asked for, shared, revoked and expired |

A folder is a path on the file row, not an object in its own right. Empty
folders therefore do not exist.

Objects in R2 are named by the file's random ID and never change. Names and
folders exist only in Postgres, so renaming or moving a file does not touch R2.

### Upload

1. The browser sends the name, folder, size and type. The app refuses anything
   over 100 MB, creates a `files` row with status `uploading` and returns a
   presigned URL.
2. The browser uploads the file to that URL in a single `PUT`, which cannot
   overwrite a file already stored. If it fails, the whole file is sent again.
3. The browser tells the app it has finished. The app checks the stored size
   against the limit and the size it was given, then sets the status to `ready`.

Only `ready` files are listed. Uploads abandoned for a day are removed.

The limit is a setting. It keeps the first version simple: no multipart uploads
to start, resume or clean up. Raising it far would mean adding them, mainly so
that a dropped connection does not restart a long upload.

The bucket needs a CORS rule that allows `PUT` from the app's origin.

If the name already exists in the folder, the UI asks whether to keep both or
replace. Replacing moves the old file to the trash.

A file with the same name, folder, size and modified time as one already there
is skipped. An interrupted folder upload can therefore be repeated.

Uploading or dropping a folder keeps the folders inside it. Files that macOS,
Windows, Dropbox and Office leave about, such as `.DS_Store`, are left out and
counted. Empty folders are lost. The browser does the walking; the server only
sees one file at a time.

### Download

The app checks the session, then redirects to a presigned URL that lasts a few
minutes and sets the original file name.

Each file also has a page at `/files/<id>`, which shows images, PDFs and text,
and opens web pages in a new tab. Its address survives renaming and moving the
file, and asks for a login first if needed.

PDFs are the only type R2 sends to open in the browser. Others could run as code.

Web pages up to 20 MB come through the app instead, so that it can add a sandbox
policy. The page runs its scripts and can load others from the internet, but the
browser treats it as a separate site. It cannot use the login, or read files or
anything else from the app. It also has no browser storage and cannot submit
forms. Download the file to open it without those limits.

### Inbox

Files not sorted yet go in the folder `Inbox`. Its page counts them and steps
through them one at a time, showing each beside its name, folder and note, with
the folders last filed into a tap away. Nothing there expires.

An iPhone adds files from its share menu, through a shortcut set up once in
Settings. The shortcut sends the file to `POST /api/inbox` as a form, with a
token of its own. That token can only add to the inbox. It cannot list, open or
change anything, and removing the phone in Settings stops it at once.

This is the one upload that passes through the app, because a shortcut that
signs, sends and confirms is much harder to set up by hand. The app holds the
file on disk for as long as it takes to pass on. The reply is plain text, which
the shortcut shows as a notification.

A web page on an iPhone cannot add itself to the share menu, and a native app is
too much to maintain for this.

### Moving several files

Files chosen in a list are moved together, or not at all if one of their names is
taken in the new folder.

### Pastes

Text pasted into the app is saved as an ordinary text file in the folder
`Pastes`, named after its first line. The Pastes page shows the latest ones.

Text on a file's page comes through the app, not straight from R2, so it is
limited to 1 MB.

### Search

A file matches if its name, folder and note contain every word, or if its name
is a near miss by trigram similarity (`pg_trgm`). Searching
inside documents is a possible later addition.

### Delete

Deleting moves a file to the trash and revokes its links. After 30 days, or on
request, the app removes the object and then the row.

## Public links

Sharing copies the file into a second bucket, `shared`, under a long random
token. The Worker is bound to that bucket only, so a fault in the public code
cannot expose files that were never shared.

The copy carries its file name, title and expiry as object metadata. For each request
the Worker:

1. Looks up the token. An unknown token returns 404.
2. Checks the metadata. It must have an expiry or an explicit permanent marker;
   anything else is refused.
3. Returns 410 if the expiry has passed.
4. Streams the file, with support for range requests.

WhatsApp and other chat apps fetch a link to build its preview. The Worker
recognises them by `User-Agent` and answers with a title, description and
picture instead of the file. The title is the one
given when sharing, or else the file name. A small image is its own picture, fetched from
`/file` below the link. Anything else, and images over 600 KB, get a standard
one. People always get the file itself, and so does a chat app the Worker does
not recognise.

Plain text opens on screen. Everything else is sent as a download, so an
uploaded HTML page cannot run on the domain. Responses also carry `nosniff` and
are not cached by anything shared.

### Expiry

Three layers, each covering for the one before:

| Layer | Does |
| --- | --- |
| Worker | Enforces the exact expiry |
| App | Deletes expired copies on a schedule |
| R2 lifecycle rule | Deletes anything under `temp/` after 90 days |

A lifecycle rule is not enough alone. Rules work in whole days, removal can take
a further 24 hours, and expiry belongs to the rule and not to the object.

Expiring copies are stored under `temp/`. A link lasts 30 days at most, well
short of the rule's 90, so that the lifecycle rule never removes a live one. The prefix
does not appear in the URL.

### Behaviour to know about

- A link is a snapshot. Replacing or editing the file does not change it.
- Revoking deletes the copy, and takes effect on the next request.
- Links keep working when the home connection is down.
- The app has no download counts, because the Worker cannot reach Postgres.
  Cloudflare keeps the Worker's request logs for a few days, in its dashboard.

## Agents

An agent is a program, such as an assistant, that adds files and asks for them
to be shared. It has a token instead of a passkey. The token works only under
`/api/agent/`, where it can:

- Upload files to a folder named after the agent, without replacing any. It gets
  back the address of the file's page, which needs a login to open.
- Add a paste. The app shows which agent added it.
- Read a paste, if it has been given the link. Listing files leaves pastes out.
- Ask to share a file it uploaded, with a lifetime, a reason and a suggested title.
- Check its own requests, including the public link once approved.
- Withdraw its own requests, which revokes the link if there is one.
- List and search files by name and folder. It also sees their sizes, types and
  dates, but not their notes.
- Ask to read files, with a lifetime and a reason, and read those allowed.
- Suggest a name and folder for a file in the inbox.

It cannot change or delete files, or create a link.

Every agent can read any paste whose link it has. The random ID in the link is
what grants access, so giving an agent the link is the permission. Moving a
paste out of the folder, or deleting it, ends that. Moving another file into the
folder lets agents that have already listed it read it, if it is text.

### Hidden folders

A folder can be hidden from agents, along with everything inside it. To them, the
files do not exist: they are not listed, cannot be asked for, and cannot be read
even if that was approved before. Renaming a hidden folder keeps it hidden.
Moving a file out of one does not.

### Reading files

An agent asks for up to 100 files at once. Its page shows each file, and any can
be unticked before approving. Access lasts up to 7 days and can be stopped
sooner. It covers those files only, and that agent only.

For each file, the agent gets an address in R2 that works for 5 minutes. Each
time is recorded in `read_log`, which is protected in the same way as the
[sharing history](#sharing-history). Neither expiry nor stopping can take back
what was already read, which will also have gone to the service that runs the
agent.

There is no search inside files, for people or agents. If it is added, it must
not be open to agents: matches reveal contents.

### Filing suggestions

A suggestion only fills in the form for sorting a file. The user still has to
save it.

### Asking to share

```mermaid
sequenceDiagram
  participant Agent
  participant App
  participant Me
  Agent->>App: Upload the file
  Agent->>App: Ask to share it
  App-->>Agent: Page for approving it
  Agent->>Me: Sends that page's address
  Me->>App: Log in, check the file, approve
  App-->>Me: Public link
  Agent->>App: Check the request
  App-->>Agent: Public link
```

Knowing the address of the page is not enough to approve: that needs a login.
Otherwise the agent, which also knows it, could approve its own request. The
file cannot change between being checked and being shared, because stored
contents never change.

`homecloud create-agent <name>` on the host prints a token. Running it again
replaces the token. Removing an agent in Settings stops its token at once.

## Sharing history

Every request, answer, link, revocation and expiry is added to `share_log`, in
the same transaction as the change itself. The entries hold their own copy of
the file name and link, so they outlast both.

A trigger refuses to change or remove entries, and no route offers to. That
guards against faults in the app and misuse of a token. It does not guard
against someone with administrator access to the host or database.

## Login

- Passkeys are the only way for a person to log in. There is no password.
- The first passkey is enrolled through a one-time link printed by a command on
  the host. The same command is the recovery route.
- Adding another passkey requires being logged in. At least two should be
  enrolled.
- A session lasts 30 days from its last use. Removing a passkey ends every
  session it started. The last passkey cannot be removed.
- Passkeys are bound to `files.alcachofa.faith`. Changing the hostname means
  enrolling them all again.

The app is reachable only from the home network and the tailnet to begin with.
It may face the internet later, so it is built as if it already does:

- Secure, HTTP-only, same-site cookies, and sessions that can be revoked.
- Rate limits on login.
- No trust placed in the client's network address.
- No enrolment for logged-out visitors without the one-time link.

## Backups

R2 would otherwise hold the only copy of each file. A nightly job on `kite`
mirrors the `files` bucket into `/data/full`, which is already backed up
off-site by restic. It uses a read-only token. A file gone from the bucket is
set aside for 30 days, so emptying the bucket does not empty the mirror. A file
deleted for good can therefore stay in backups for some time.

Postgres is already dumped and backed up nightly. Because objects never change
and stay for 30 days after deletion, a restored database matches a recent
mirror. The `shared` bucket is not backed up; it holds only copies.

## Repositories

| Repository | Change |
| --- | --- |
| `EdwardSalkeld/homecloud` | App, UI, migrations, the Worker and `share.salkeld.net` |
| `EdwardSalkeld/lab` | Service, database, proxy route, secrets and nightly mirror |
| `EdwardSalkeld/site-infra` | Buckets and bucket rules |
| `brokensbone/webstack` | `files.alcachofa.faith` |

Deploying the Worker creates the DNS record for `share.salkeld.net`. A custom
domain needs its Worker to exist first, so `site-infra` could not create it
ahead of the first deploy.

## Open questions

- **Permanent links.** The data model and Worker leave room for them, but the
  first version creates only expiring links. Permanent copies would go under
  `keep/`, outside the lifecycle rule. To decide: whether replacing a file
  updates its permanent link.
- **Passcodes on links.** Possible later as an option for each link.
- **Post-quantum key exchange.** Whether R2's S3 endpoint supports a hybrid key
  exchange is untested. Uploads and downloads use it directly.
