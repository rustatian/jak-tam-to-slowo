-- One row is one iOS device registered by a user for APNs push notifications.
-- token is the lowercase hexadecimal APNs device token (64 to 200 hex characters).
-- A physical device token belongs to at most one user at a time. Registering it for another signed-in account moves the token to that user.
CREATE TABLE devices (
	token text NOT NULL CHECK (char_length(token) >= 64 AND char_length(token) <= 200),
	user_id text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
	environment text NOT NULL DEFAULT 'production' CHECK (environment IN ('production', 'sandbox')),
	updated_at timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (token)
);
