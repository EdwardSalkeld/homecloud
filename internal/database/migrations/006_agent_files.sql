-- Agents see nothing in these folders or in any folder inside them.
CREATE TABLE hidden_folders (
    folder text PRIMARY KEY CHECK (folder <> '')
);

CREATE TABLE read_requests (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id uuid NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
    seconds bigint NOT NULL,
    reason text NOT NULL,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'dismissed', 'withdrawn')),
    created_at timestamptz NOT NULL DEFAULT now(),
    -- Set on approval. Brought forward to end access early.
    expires_at timestamptz,
    CHECK ((status = 'approved') = (expires_at IS NOT NULL))
);

CREATE TABLE read_request_files (
    request_id uuid NOT NULL REFERENCES read_requests (id) ON DELETE CASCADE,
    file_id uuid NOT NULL REFERENCES files (id) ON DELETE CASCADE,
    -- The user can approve some of the files and not others.
    allowed boolean NOT NULL DEFAULT false,
    PRIMARY KEY (request_id, file_id)
);

CREATE INDEX read_request_files_file_id ON read_request_files (file_id);

-- What agents have asked to read, been allowed to and read. Like share_log, it
-- refers to nothing so that it outlasts everything.
CREATE TABLE read_log (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at timestamptz NOT NULL DEFAULT now(),
    event text NOT NULL CHECK (event IN ('requested', 'approved', 'dismissed', 'withdrawn', 'ended', 'read')),
    agent text NOT NULL,
    request_id uuid NOT NULL,
    -- Folder and name of each file at the time.
    files text[] NOT NULL,
    reason text NOT NULL,
    expires_at timestamptz
);

CREATE FUNCTION refuse_read_log_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'the read log can only be added to';
END $$;

CREATE TRIGGER read_log_append_only BEFORE UPDATE OR DELETE OR TRUNCATE ON read_log
    FOR EACH STATEMENT EXECUTE FUNCTION refuse_read_log_change();

-- Where an agent thinks a file in the inbox belongs. The latest one counts.
CREATE TABLE filing_suggestions (
    file_id uuid PRIMARY KEY REFERENCES files (id) ON DELETE CASCADE,
    agent_id uuid NOT NULL REFERENCES agents (id) ON DELETE CASCADE,
    folder text NOT NULL,
    name text NOT NULL
);
