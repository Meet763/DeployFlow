ALTER TABLE credential_references ADD COLUMN status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','revoked'));
