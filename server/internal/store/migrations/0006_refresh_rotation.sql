-- A2: atomic refresh-token rotation with a short grace window.
-- replaced_by: id of the token this one was rotated into (NULL = revoked by logout / password reset).
-- rotated_at:  unix seconds of that rotation; presenting the token again within the grace
--              window (60 s) is a benign retry, not theft.
ALTER TABLE refresh_tokens ADD COLUMN replaced_by TEXT;
ALTER TABLE refresh_tokens ADD COLUMN rotated_at INTEGER;
