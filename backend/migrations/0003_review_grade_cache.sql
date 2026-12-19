CREATE TABLE review_grade_cache (
	card_id uuid NOT NULL REFERENCES cards (id) ON DELETE CASCADE,
	direction text NOT NULL CHECK (direction IN ('ru-pl', 'pl-ru')),
	answer_key text NOT NULL CHECK (answer_key <> ''),
	grade text NOT NULL CHECK (grade IN ('correct', 'almost', 'again')),
	explanation text NOT NULL CHECK (char_length(explanation) >= 1 AND char_length(explanation) <= 500),
	created_by uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	created_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (card_id, direction, answer_key)
);

CREATE INDEX review_grade_cache_created_by_idx ON review_grade_cache (created_by);
