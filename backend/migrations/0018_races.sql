-- One row is one race of a group.
-- open_group_id equals group_id while status is 'open' and is NULL otherwise, so UNIQUE (open_group_id)
-- enforces at most one open race per group on PostgreSQL 16 and Aurora DSQL without an async partial index.
-- UNIQUE (id) is the target of later foreign keys to a race.
-- shortcut: a group delete cascades to races and race_participants in one transaction, and Aurora DSQL
-- lets one transaction change 3,000 rows. Delete in parts before the races of one group can pass that count.
-- https://docs.aws.amazon.com/aurora-dsql/latest/userguide/CHAP_quotas.html#SECTION_database-limits
-- https://docs.aws.amazon.com/aurora-dsql/latest/userguide/create-table-syntax-support.html#create-table-fk-actions
CREATE TABLE races (
	group_id uuid NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
	id uuid NOT NULL DEFAULT gen_random_uuid(),
	open_group_id uuid UNIQUE,
	direction text NOT NULL CHECK (direction IN ('ru-pl', 'pl-ru')),
	target integer NOT NULL CHECK (target >= 1 AND target <= 100),
	status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'finished', 'cancelled')),
	created_by text REFERENCES users (id) ON DELETE SET NULL,
	winner_id text REFERENCES users (id) ON DELETE SET NULL,
	created_at timestamptz NOT NULL DEFAULT now(),
	started_at timestamptz,
	finished_at timestamptz,
	version integer NOT NULL DEFAULT 0,
	PRIMARY KEY (group_id, id),
	UNIQUE (id),
	CHECK ((status = 'open') = (open_group_id IS NOT NULL)),
	CHECK (open_group_id IS NULL OR open_group_id = group_id),
	CHECK ((status = 'open') = (finished_at IS NULL))
);
