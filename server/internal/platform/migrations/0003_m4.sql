-- M4: fee snapshot attached to a parking session.
--
-- Fee rules themselves live on the phone; only the snapshot that was in effect
-- when the session started is synced, so family members see the same estimate
-- even if the rule is later edited or deleted.
ALTER TABLE parking_session ADD COLUMN fee_json TEXT NOT NULL DEFAULT '';
