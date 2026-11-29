-- One row is one member who joined one race.
-- race_id is first in the primary key, because the cascade from races finds the rows by race_id.
-- user_id is nullable so account deletion keeps past race rows without a user link.
CREATE TABLE race_participants (
	race_id uuid NOT NULL REFERENCES races (id) ON DELETE CASCADE,
	id uuid NOT NULL DEFAULT gen_random_uuid(),
	user_id text REFERENCES users (id) ON DELETE SET NULL,
	score integer NOT NULL DEFAULT 0 CHECK (score >= 0),
	joined_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (race_id, id),
	UNIQUE (race_id, user_id)
);
