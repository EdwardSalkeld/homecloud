-- When the file last changed folder, to offer the folders filed into lately.
ALTER TABLE files ADD COLUMN moved_at timestamptz;

-- A device, such as a phone, that can add files to the inbox without a login.
CREATE TABLE inbox_devices (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    label text NOT NULL,
    token_hash bytea NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz
);
