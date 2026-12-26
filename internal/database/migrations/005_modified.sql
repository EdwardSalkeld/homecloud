-- When the file last changed on the device it came from, if that is known.
ALTER TABLE files ADD COLUMN modified_at timestamptz;
