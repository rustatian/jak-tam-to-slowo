DELETE FROM reviews r
WHERE NOT EXISTS (SELECT 1 FROM cards c WHERE c.id = r.card_id);

ALTER TABLE reviews
	ADD CONSTRAINT reviews_card_id_fkey FOREIGN KEY (card_id) REFERENCES cards (id) ON DELETE CASCADE;

ALTER TABLE cards
	ADD CONSTRAINT cards_grammar_kind_check CHECK ((kind = 'grammar') = (grammar IS NOT NULL));

CREATE INDEX devices_user_updated_idx ON devices (user_id, updated_at DESC);

CREATE INDEX races_group_past_idx ON races (group_id, finished_at DESC, id DESC) WHERE status <> 'open';

CREATE INDEX cards_group_active_kind_idx ON cards (group_id, kind, id) WHERE NOT archived;

CREATE INDEX users_group_id_idx ON users (group_id) WHERE group_id IS NOT NULL;

CREATE INDEX card_progress_user_id_idx ON card_progress (user_id);

CREATE INDEX reviews_card_id_idx ON reviews (card_id);
