CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE files (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    folder text NOT NULL DEFAULT '',
    name text NOT NULL,
    size bigint NOT NULL CHECK (size >= 0),
    content_type text NOT NULL,
    note text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'uploading' CHECK (status IN ('uploading', 'ready')),
    -- Decided when the upload starts, applied when it finishes.
    replace_existing boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz
);

CREATE UNIQUE INDEX files_live_name ON files (folder, name)
    WHERE status = 'ready' AND deleted_at IS NULL;

-- name and size are copied because a link can outlive the file it came from.
CREATE TABLE shares (
    token text PRIMARY KEY,
    file_id uuid REFERENCES files (id) ON DELETE SET NULL,
    name text NOT NULL,
    size bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- NULL means permanent. Nothing creates permanent links yet.
    expires_at timestamptz
);

CREATE INDEX shares_file_id ON shares (file_id);

CREATE TABLE passkeys (
    id bytea PRIMARY KEY,
    credential jsonb NOT NULL,
    label text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

-- Removing a passkey logs out every session it started.
CREATE TABLE sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash bytea NOT NULL UNIQUE,
    passkey_id bytea NOT NULL REFERENCES passkeys (id) ON DELETE CASCADE,
    user_agent text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE TABLE enrolments (
    token_hash bytea PRIMARY KEY,
    expires_at timestamptz NOT NULL
);
