CREATE TABLE groups (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	name text NOT NULL,
	created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE users (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	email text NOT NULL UNIQUE,
	password_hash text NOT NULL DEFAULT '',
	display_name text NOT NULL DEFAULT '',
	direction text NOT NULL DEFAULT 'ru-pl' CHECK (direction IN ('ru-pl', 'pl-ru')),
	ai_consent_at timestamptz,
	reminder boolean,
	group_id uuid REFERENCES groups (id) ON DELETE SET NULL,
	-- Compatibility columns retained until the auth cutover removes invitations.
	invites_day date,
	invites_count integer,
	created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	access_token_hash text NOT NULL UNIQUE,
	refresh_token_hash text NOT NULL UNIQUE,
	access_expires_at timestamptz NOT NULL,
	refresh_expires_at timestamptz NOT NULL,
	created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX sessions_user_id ON sessions (user_id);

CREATE TABLE cards (
	group_id uuid NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
	id uuid NOT NULL DEFAULT gen_random_uuid(),
	kind text NOT NULL DEFAULT 'translation' CHECK (kind IN ('translation', 'grammar', 'idiom')),
	pl text NOT NULL,
	ru text NOT NULL,
	example_pl text NOT NULL,
	example_ru text NOT NULL,
	meaning_ru text NOT NULL,
	alternatives_pl jsonb NOT NULL DEFAULT '[]',
	alternatives_ru jsonb NOT NULL DEFAULT '[]',
	grammar jsonb,
	archived boolean NOT NULL DEFAULT false,
	created_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (group_id, id),
	UNIQUE (id)
);

CREATE TABLE card_progress (
	user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	card_id uuid NOT NULL REFERENCES cards (id) ON DELETE CASCADE,
	correct integer NOT NULL,
	incorrect integer NOT NULL,
	last_correct_at timestamptz,
	last_incorrect_at timestamptz,
	version integer NOT NULL,
	PRIMARY KEY (card_id, user_id)
);

CREATE TABLE reviews (
	user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	attempt_id uuid NOT NULL,
	card_id uuid NOT NULL,
	grade text NOT NULL CHECK (grade IN ('correct', 'almost', 'again')),
	PRIMARY KEY (user_id, attempt_id)
);

CREATE TABLE races (
	group_id uuid NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
	id uuid NOT NULL DEFAULT gen_random_uuid(),
	direction text NOT NULL CHECK (direction IN ('ru-pl', 'pl-ru')),
	target integer NOT NULL CHECK (target >= 1 AND target <= 100),
	status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'finished', 'cancelled')),
	created_by uuid REFERENCES users (id) ON DELETE SET NULL,
	winner_id uuid REFERENCES users (id) ON DELETE SET NULL,
	created_at timestamptz NOT NULL DEFAULT now(),
	started_at timestamptz,
	finished_at timestamptz,
	version integer NOT NULL DEFAULT 0,
	PRIMARY KEY (group_id, id),
	UNIQUE (id),
	CHECK ((status = 'open') = (finished_at IS NULL))
);

CREATE UNIQUE INDEX races_one_open_per_group ON races (group_id) WHERE status = 'open';

CREATE TABLE race_participants (
	race_id uuid NOT NULL REFERENCES races (id) ON DELETE CASCADE,
	id uuid NOT NULL DEFAULT gen_random_uuid(),
	user_id uuid REFERENCES users (id) ON DELETE SET NULL,
	score integer NOT NULL DEFAULT 0 CHECK (score >= 0),
	joined_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (race_id, id),
	UNIQUE (race_id, user_id)
);

CREATE TABLE race_events (
	race_id uuid NOT NULL REFERENCES races (id) ON DELETE CASCADE,
	version integer NOT NULL CHECK (version >= 1),
	user_id uuid REFERENCES users (id) ON DELETE SET NULL,
	attempt_id uuid NOT NULL,
	card_id uuid NOT NULL,
	grade text NOT NULL CHECK (grade IN ('correct', 'almost', 'again')),
	delta integer NOT NULL CHECK (delta IN (-1, 0, 1)),
	score_after integer NOT NULL CHECK (score_after >= 0),
	created_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (race_id, version),
	UNIQUE (user_id, attempt_id)
);

CREATE TABLE devices (
	token text PRIMARY KEY CHECK (char_length(token) >= 64 AND char_length(token) <= 200),
	user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	environment text NOT NULL DEFAULT 'production' CHECK (environment IN ('production', 'sandbox')),
	updated_at timestamptz NOT NULL DEFAULT now()
);

-- Compatibility tables retained until auth and synchronous AI replace invitations and async jobs.
CREATE TABLE invitations (
	id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
	group_id uuid REFERENCES groups (id) ON DELETE CASCADE,
	email text NOT NULL,
	token_hash text NOT NULL UNIQUE,
	invited_by uuid REFERENCES users (id) ON DELETE SET NULL,
	failure text,
	created_at timestamptz NOT NULL DEFAULT now(),
	expires_at timestamptz NOT NULL
);

CREATE TABLE jobs (
	user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	id uuid NOT NULL DEFAULT gen_random_uuid(),
	kind text NOT NULL,
	status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed')),
	input jsonb NOT NULL,
	result jsonb,
	error text,
	created_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (user_id, id)
);
