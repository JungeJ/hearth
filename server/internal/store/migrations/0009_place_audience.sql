-- Place audience: which family members a place applies to.
--   places.audience   'all' (every member, the default and today's behaviour) or 'some' (only place_members)
--   place_members     the chosen members; 'some' with no rows means nobody, so a member who leaves
--                     never silently widens a place to everyone
ALTER TABLE places ADD COLUMN audience TEXT NOT NULL DEFAULT 'all';
CREATE TABLE place_members (
  place_id TEXT NOT NULL REFERENCES places(id) ON DELETE CASCADE,
  user_id  TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  PRIMARY KEY (place_id, user_id)
);
CREATE INDEX place_members_user ON place_members(user_id);
