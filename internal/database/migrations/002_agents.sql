-- An agent is a program allowed to add files and ask for them to be shared.
CREATE TABLE agents (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Also the folder its uploads go into.
    label text NOT NULL UNIQUE,
    token_hash bytea NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);

-- NULL for the user's own uploads.
ALTER TABLE files ADD COLUMN agent_id uuid REFERENCES agents (id) ON DELETE SET NULL;

CREATE TABLE share_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id uuid NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
    file_id uuid NOT NULL REFERENCES files (id) ON DELETE CASCADE,
    seconds bigint NOT NULL,
    reason text NOT NULL,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'dismissed', 'withdrawn')),
    -- Emptied when an approved link is revoked or expires.
    share_token text REFERENCES shares (token) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX share_requests_pending ON share_requests (file_id) WHERE status = 'pending';

-- What has been shared, kept after the file, link and agent have gone. It
-- therefore copies what it needs and refers to nothing.
CREATE TABLE share_log (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at timestamptz NOT NULL DEFAULT now(),
    event text NOT NULL CHECK (event IN
        ('requested', 'approved', 'dismissed', 'withdrawn', 'created', 'revoked', 'expired')),
    -- The agent that asked, or NULL where none was involved.
    agent text,
    file_id uuid,
    name text NOT NULL,
    size bigint NOT NULL,
    reason text NOT NULL DEFAULT '',
    token text,
    expires_at timestamptz
);

INSERT INTO share_log (at, event, file_id, name, size, token, expires_at)
    SELECT created_at, 'created', file_id, name, size, token, expires_at FROM shares ORDER BY created_at;

CREATE FUNCTION refuse_share_log_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'the share log can only be added to';
END $$;

CREATE TRIGGER share_log_append_only BEFORE UPDATE OR DELETE OR TRUNCATE ON share_log
    FOR EACH STATEMENT EXECUTE FUNCTION refuse_share_log_change();
