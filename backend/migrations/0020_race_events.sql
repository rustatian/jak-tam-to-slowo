-- One row is one scored answer in a race.
-- race_id is first in the primary key, because the cascade from races finds the rows by race_id.
-- user_id is nullable so account deletion keeps past race events without a user link.
CREATE TABLE race_events (
	race_id uuid NOT NULL REFERENCES races (id) ON DELETE CASCADE,
	version integer NOT NULL CHECK (version >= 1),
	user_id text REFERENCES users (id) ON DELETE SET NULL,
	attempt_id uuid NOT NULL,
	card_id uuid NOT NULL,
	grade text NOT NULL CHECK (grade IN ('correct', 'almost', 'again')),
	delta integer NOT NULL CHECK (delta IN (-1, 0, 1)),
	score_after integer NOT NULL CHECK (score_after >= 0),
	created_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (race_id, version),
	UNIQUE (user_id, attempt_id)
);
