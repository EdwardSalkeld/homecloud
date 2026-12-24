-- What a chat app shows for a link, in place of the file's name if not empty.
ALTER TABLE shares ADD COLUMN title text NOT NULL DEFAULT '';
-- The agent's suggestion. The user can change it when approving.
ALTER TABLE share_requests ADD COLUMN title text NOT NULL DEFAULT '';
