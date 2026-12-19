package db

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rustatian/jak-tam-to-slowo/backend/internal/dbtest"
	"github.com/rustatian/jak-tam-to-slowo/backend/migrations"
)

func baseline(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	if _, err := Migrate(t.Context(), pool, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestBaselineTables(t *testing.T) {
	tests := []struct {
		name    string
		columns string
	}{
		{name: "card_progress", columns: "user_id,card_id,correct,incorrect,last_correct_at,last_incorrect_at,version"},
		{name: "cards", columns: "group_id,id,kind,pl,ru,example_pl,example_ru,meaning_ru,alternatives_pl,alternatives_ru,grammar,archived,created_at"},
		{name: "devices", columns: "token,user_id,environment,updated_at"},
		{name: "groups", columns: "id,name,created_at"},
		{name: "race_events", columns: "race_id,version,user_id,attempt_id,card_id,grade,delta,score_after,created_at"},
		{name: "race_participants", columns: "race_id,id,user_id,score,joined_at"},
		{name: "races", columns: "group_id,id,direction,target,status,created_by,winner_id,created_at,started_at,finished_at,version"},
		{name: "review_grade_cache", columns: "card_id,direction,answer_key,grade,explanation,created_by,created_at"},
		{name: "reviews", columns: "user_id,attempt_id,card_id,grade"},
		{name: "sessions", columns: "id,user_id,access_token_hash,refresh_token_hash,access_expires_at,refresh_expires_at,created_at"},
		{name: "users", columns: "id,email,password_hash,display_name,direction,ai_consent_at,reminder,group_id,created_at"},
	}
	ctx := t.Context()
	pool := baseline(t)
	want := []string{"schema_migrations"}
	for _, tt := range tests {
		want = append(want, tt.name)
		t.Run(tt.name, func(t *testing.T) {
			var columns string
			err := pool.QueryRow(ctx, "SELECT coalesce(string_agg(column_name, ',' ORDER BY ordinal_position), '') FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1", tt.name).Scan(&columns)
			if err != nil {
				t.Fatal(err)
			}
			if columns != tt.columns {
				t.Errorf("columns = %s, want %s", columns, tt.columns)
			}
		})
	}
	slices.Sort(want)
	var tables []string
	if err := pool.QueryRow(ctx, "SELECT array_agg(table_name::text ORDER BY table_name) FROM information_schema.tables WHERE table_schema = current_schema()").Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tables, want) {
		t.Errorf("tables = %v, want %v", tables, want)
	}
}

func TestBaselineIndexes(t *testing.T) {
	tests := []struct {
		name    string
		table   string
		columns string
		unique  bool
		partial bool
	}{
		{name: "sessions_user_id", table: "sessions", columns: "user_id", unique: false, partial: false},
		{name: "races_one_open_per_group", table: "races", columns: "group_id", unique: true, partial: true},
		{name: "devices_user_updated_idx", table: "devices", columns: "user_id,updated_at", unique: false, partial: false},
		{name: "races_group_past_idx", table: "races", columns: "group_id,finished_at,id", unique: false, partial: true},
		{name: "cards_group_active_kind_idx", table: "cards", columns: "group_id,kind,id", unique: false, partial: true},
		{name: "users_group_id_idx", table: "users", columns: "group_id", unique: false, partial: true},
		{name: "card_progress_user_id_idx", table: "card_progress", columns: "user_id", unique: false, partial: false},
		{name: "reviews_card_id_idx", table: "reviews", columns: "card_id", unique: false, partial: false},
		{name: "review_grade_cache_created_by_idx", table: "review_grade_cache", columns: "created_by", unique: false, partial: false},
	}
	ctx := t.Context()
	pool := baseline(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var table, columns string
			var unique, partial bool
			err := pool.QueryRow(ctx, `SELECT t.relname, i.indisunique, i.indpred IS NOT NULL, (SELECT string_agg(a.attname, ',' ORDER BY k.n)
					FROM unnest(i.indkey::int2[]) WITH ORDINALITY AS k (attnum, n) JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.attnum)
				FROM pg_index i JOIN pg_class t ON t.oid = i.indrelid WHERE i.indexrelid = to_regclass($1)`, tt.name).Scan(&table, &unique, &partial, &columns)
			if err != nil {
				t.Fatal(err)
			}
			if table != tt.table || columns != tt.columns || unique != tt.unique || partial != tt.partial {
				t.Errorf("index = %s(%s) unique=%v partial=%v, want %s(%s) unique=%v partial=%v", table, columns, unique, partial, tt.table, tt.columns, tt.unique, tt.partial)
			}
		})
	}
}

func sqlState(err error) string {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return pgErr.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func TestBaselineRules(t *testing.T) {
	ctx := t.Context()
	pool := baseline(t)
	const (
		ts    = "2026-12-07T00:00:00Z"
		g1    = "00000000-0000-4000-8000-000000000001"
		g2    = "00000000-0000-4000-8000-000000000002"
		u1    = "00000000-0000-4000-8000-000000000011"
		u2    = "00000000-0000-4000-8000-000000000012"
		u3    = "00000000-0000-4000-8000-000000000013"
		c1    = "00000000-0000-4000-8000-000000000021"
		c2    = "00000000-0000-4000-8000-000000000022"
		c3    = "00000000-0000-4000-8000-000000000023"
		r1    = "00000000-0000-4000-8000-000000000031"
		r2    = "00000000-0000-4000-8000-000000000032"
		r3    = "00000000-0000-4000-8000-000000000033"
		s1    = "00000000-0000-4000-8000-000000000041"
		s2    = "00000000-0000-4000-8000-000000000042"
		s3    = "00000000-0000-4000-8000-000000000043"
		att1  = "00000000-0000-4000-8000-000000000051"
		att2  = "00000000-0000-4000-8000-000000000052"
		att3  = "00000000-0000-4000-8000-000000000053"
		miss  = "ffffffff-ffff-4fff-8fff-ffffffffffff"
		tok64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	)
	for _, sql := range []string{
		"INSERT INTO groups (id, name) VALUES ('" + g1 + "', 'Rodzina'), ('" + g2 + "', 'Praca')",
		"INSERT INTO users (id, email, password_hash, group_id) VALUES ('" + u1 + "', 'ola@example.com', 'hash', '" + g1 + "')",
		"INSERT INTO cards (group_id, id, pl, ru, example_pl, example_ru, meaning_ru) VALUES ('" + g1 + "', '" + c1 + "', 'dom', 'дом', 'To jest dom.', 'Это дом.', 'здание'), ('" + g1 + "', '" + c3 + "', 'kot', 'кот', 'To jest kot.', 'Это кот.', 'животное')",
		"INSERT INTO card_progress (user_id, card_id, correct, incorrect, version) VALUES ('" + u1 + "', '" + c1 + "', 1, 0, 1)",
		"INSERT INTO reviews (user_id, attempt_id, card_id, grade) VALUES ('" + u1 + "', '" + att1 + "', '" + c1 + "', 'correct'), ('" + u1 + "', '" + att3 + "', '" + c3 + "', 'correct')",
		"INSERT INTO review_grade_cache (card_id, direction, answer_key, grade, explanation, created_by) VALUES ('" + c1 + "', 'ru-pl', 'chata', 'correct', 'To też znaczy dom.', '" + u1 + "'), ('" + c3 + "', 'ru-pl', 'pies', 'again', 'To inne słowo.', '" + u1 + "')",
		"INSERT INTO races (group_id, id, direction, target, status) VALUES ('" + g1 + "', '" + r1 + "', 'ru-pl', 5, 'open')",
		"INSERT INTO sessions (id, user_id, access_token_hash, refresh_token_hash, access_expires_at, refresh_expires_at) VALUES ('" + s1 + "', '" + u1 + "', 'ah1', 'rh1', '" + ts + "', '" + ts + "')",
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	tests := []struct {
		name     string
		sql      string
		wantCode string
	}{
		{name: "rejects user without password_hash", sql: "INSERT INTO users (id, email) VALUES ('" + u3 + "', 'nohash@example.com')", wantCode: "23502"},
		{name: "rejects invalid user direction", sql: "INSERT INTO users (id, email, password_hash, direction) VALUES ('" + u2 + "', 'a@example.com', 'hash', 'xx')", wantCode: "23514"},
		{name: "rejects duplicate user email", sql: "INSERT INTO users (id, email, password_hash) VALUES ('" + u2 + "', 'ola@example.com', 'hash')", wantCode: "23505"},
		{name: "rejects missing user group FK", sql: "INSERT INTO users (id, email, password_hash, group_id) VALUES ('" + u3 + "', 'c@example.com', 'hash', '" + miss + "')", wantCode: "23503"},
		{name: "rejects duplicate session access token hash", sql: "INSERT INTO sessions (id, user_id, access_token_hash, refresh_token_hash, access_expires_at, refresh_expires_at) VALUES ('" + s2 + "', '" + u1 + "', 'ah1', 'rh2', '" + ts + "', '" + ts + "')", wantCode: "23505"},
		{name: "rejects duplicate session refresh token hash", sql: "INSERT INTO sessions (id, user_id, access_token_hash, refresh_token_hash, access_expires_at, refresh_expires_at) VALUES ('" + s3 + "', '" + u1 + "', 'ah2', 'rh1', '" + ts + "', '" + ts + "')", wantCode: "23505"},
		{name: "rejects invalid card kind", sql: "INSERT INTO cards (group_id, kind, pl, ru, example_pl, example_ru, meaning_ru) VALUES ('" + g1 + "', 'x', 'dom', 'дом', 'To jest dom.', 'Это дом.', 'здание')", wantCode: "23514"},
		{name: "accepts idiom card kind", sql: "INSERT INTO cards (group_id, id, kind, pl, ru, example_pl, example_ru, meaning_ru) VALUES ('" + g1 + "', '" + c2 + "', 'idiom', 'prosto z mostu', 'напрямик', 'Mówię prosto z mostu.', 'Говорю напрямик.', 'прямо')"},
		{name: "rejects same card ID in another group", sql: "INSERT INTO cards (group_id, id, pl, ru, example_pl, example_ru, meaning_ru) VALUES ('" + g2 + "', '" + c1 + "', 'dom', 'дом', 'To jest dom.', 'Это дом.', 'здание')", wantCode: "23505"},
		{name: "rejects duplicate progress row", sql: "INSERT INTO card_progress (user_id, card_id, correct, incorrect, version) VALUES ('" + u1 + "', '" + c1 + "', 1, 0, 1)", wantCode: "23505"},
		{name: "rejects duplicate review attempt", sql: "INSERT INTO reviews (user_id, attempt_id, card_id, grade) VALUES ('" + u1 + "', '" + att1 + "', '" + c1 + "', 'correct')", wantCode: "23505"},
		{name: "rejects invalid review grade", sql: "INSERT INTO reviews (user_id, attempt_id, card_id, grade) VALUES ('" + u1 + "', '" + att2 + "', '" + c1 + "', 'x')", wantCode: "23514"},
		{name: "rejects second open race in same group", sql: "INSERT INTO races (group_id, id, direction, target, status) VALUES ('" + g1 + "', '" + r2 + "', 'pl-ru', 10, 'open')", wantCode: "23505"},
		{name: "accepts finished race alongside open race", sql: "INSERT INTO races (group_id, id, direction, target, status, finished_at) VALUES ('" + g1 + "', '" + r3 + "', 'pl-ru', 10, 'finished', '" + ts + "')"},
		{name: "rejects finished race without finished_at", sql: "INSERT INTO races (group_id, direction, target, status) VALUES ('" + g2 + "', 'ru-pl', 5, 'finished')", wantCode: "23514"},
		{name: "rejects short device token", sql: "INSERT INTO devices (token, user_id) VALUES ('short', '" + u1 + "')", wantCode: "23514"},
		{name: "accepts 64-char device token", sql: "INSERT INTO devices (token, user_id) VALUES ('" + tok64 + "', '" + u1 + "')"},
		{name: "rejects grammar card without grammar json", sql: "INSERT INTO cards (group_id, kind, pl, ru, example_pl, example_ru, meaning_ru) VALUES ('" + g1 + "', 'grammar', 'domem', '', 'Idę do ___.', '', '')", wantCode: "23514"},
		{name: "rejects translation card with grammar json", sql: "INSERT INTO cards (group_id, kind, pl, ru, example_pl, example_ru, meaning_ru, grammar) VALUES ('" + g1 + "', 'translation', 'dom', 'дом', 'To dom.', 'Это дом.', 'здание', '{}')", wantCode: "23514"},
		{name: "rejects review for nonexistent card", sql: "INSERT INTO reviews (user_id, attempt_id, card_id, grade) VALUES ('" + u1 + "', '" + att2 + "', '" + miss + "', 'correct')", wantCode: "23503"},
		{name: "rejects duplicate review grade cache key", sql: "INSERT INTO review_grade_cache (card_id, direction, answer_key, grade, explanation, created_by) VALUES ('" + c1 + "', 'ru-pl', 'chata', 'again', 'Inna odpowiedź.', '" + u1 + "')", wantCode: "23505"},
		{name: "rejects invalid review grade cache direction", sql: "INSERT INTO review_grade_cache (card_id, direction, answer_key, grade, explanation, created_by) VALUES ('" + c1 + "', 'xx', 'chata', 'correct', 'Dobrze.', '" + u1 + "')", wantCode: "23514"},
		{name: "rejects empty review grade cache answer_key", sql: "INSERT INTO review_grade_cache (card_id, direction, answer_key, grade, explanation, created_by) VALUES ('" + c1 + "', 'ru-pl', '', 'correct', 'Dobrze.', '" + u1 + "')", wantCode: "23514"},
		{name: "rejects invalid review grade cache grade", sql: "INSERT INTO review_grade_cache (card_id, direction, answer_key, grade, explanation, created_by) VALUES ('" + c1 + "', 'ru-pl', 'domek', 'x', 'Dobrze.', '" + u1 + "')", wantCode: "23514"},
		{name: "rejects empty review grade cache explanation", sql: "INSERT INTO review_grade_cache (card_id, direction, answer_key, grade, explanation, created_by) VALUES ('" + c1 + "', 'ru-pl', 'domek', 'correct', '', '" + u1 + "')", wantCode: "23514"},
		{name: "rejects 501-char review grade cache explanation", sql: "INSERT INTO review_grade_cache (card_id, direction, answer_key, grade, explanation, created_by) VALUES ('" + c1 + "', 'ru-pl', 'domek', 'correct', '" + strings.Repeat("a", 501) + "', '" + u1 + "')", wantCode: "23514"},
		{name: "rejects review grade cache for nonexistent card", sql: "INSERT INTO review_grade_cache (card_id, direction, answer_key, grade, explanation, created_by) VALUES ('" + miss + "', 'ru-pl', 'chata', 'correct', 'Dobrze.', '" + u1 + "')", wantCode: "23503"},
		{name: "rejects review grade cache for nonexistent creator", sql: "INSERT INTO review_grade_cache (card_id, direction, answer_key, grade, explanation, created_by) VALUES ('" + c1 + "', 'ru-pl', 'domek', 'correct', 'Dobrze.', '" + miss + "')", wantCode: "23503"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, tt.sql)
			if got := sqlState(err); got != tt.wantCode {
				t.Errorf("SQLSTATE %q (%v), want %q\n%s", got, err, tt.wantCode, strings.TrimSpace(tt.sql))
			}
		})
	}

	countRows := func(t *testing.T, sql string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return n
	}

	t.Run("cascades card deletion to reviews", func(t *testing.T) {
		if got := countRows(t, "SELECT count(*) FROM reviews WHERE card_id = '"+c3+"'"); got != 1 {
			t.Fatalf("reviews for c3 before delete = %d, want 1", got)
		}
		if _, err := pool.Exec(ctx, "DELETE FROM cards WHERE id = '"+c3+"'"); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name string
			sql  string
			want int
		}{
			{name: "reviews for c3", sql: "SELECT count(*) FROM reviews WHERE card_id = '" + c3 + "'", want: 0},
			{name: "reviews for c1", sql: "SELECT count(*) FROM reviews WHERE card_id = '" + c1 + "'", want: 1},
			{name: "review_grade_cache for c3", sql: "SELECT count(*) FROM review_grade_cache WHERE card_id = '" + c3 + "'", want: 0},
			{name: "review_grade_cache for c1", sql: "SELECT count(*) FROM review_grade_cache WHERE card_id = '" + c1 + "'", want: 1},
			{name: "card_progress for u1", sql: "SELECT count(*) FROM card_progress WHERE user_id = '" + u1 + "'", want: 1},
			{name: "sessions for u1", sql: "SELECT count(*) FROM sessions WHERE user_id = '" + u1 + "'", want: 1},
			{name: "devices for u1", sql: "SELECT count(*) FROM devices WHERE user_id = '" + u1 + "'", want: 1},
		} {
			if got := countRows(t, tc.sql); got != tc.want {
				t.Errorf("%s = %d, want %d", tc.name, got, tc.want)
			}
		}
	})

	t.Run("cascades user deletion to progress, reviews, sessions, devices", func(t *testing.T) {
		if _, err := pool.Exec(ctx, "DELETE FROM users WHERE id = '"+u1+"'"); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name string
			sql  string
			want int
		}{
			{name: "card_progress for u1", sql: "SELECT count(*) FROM card_progress WHERE user_id = '" + u1 + "'", want: 0},
			{name: "reviews for u1", sql: "SELECT count(*) FROM reviews WHERE user_id = '" + u1 + "'", want: 0},
			{name: "review_grade_cache for u1", sql: "SELECT count(*) FROM review_grade_cache WHERE created_by = '" + u1 + "'", want: 0},
			{name: "sessions for u1", sql: "SELECT count(*) FROM sessions WHERE user_id = '" + u1 + "'", want: 0},
			{name: "devices for u1", sql: "SELECT count(*) FROM devices WHERE user_id = '" + u1 + "'", want: 0},
		} {
			if got := countRows(t, tc.sql); got != tc.want {
				t.Errorf("%s = %d, want %d", tc.name, got, tc.want)
			}
		}
		if got := countRows(t, "SELECT count(*) FROM cards WHERE group_id = '"+g1+"'"); got < 2 {
			t.Errorf("cards for g1 = %d, want >= 2", got)
		}
		if got := countRows(t, "SELECT count(*) FROM races WHERE group_id = '"+g1+"'"); got < 2 {
			t.Errorf("races for g1 = %d, want >= 2", got)
		}
	})

	t.Run("cascades group deletion to cards and races", func(t *testing.T) {
		if _, err := pool.Exec(ctx, "DELETE FROM groups WHERE id = '"+g1+"'"); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name string
			sql  string
			want int
		}{
			{name: "cards for g1", sql: "SELECT count(*) FROM cards WHERE group_id = '" + g1 + "'", want: 0},
			{name: "races for g1", sql: "SELECT count(*) FROM races WHERE group_id = '" + g1 + "'", want: 0},
		} {
			if got := countRows(t, tc.sql); got != tc.want {
				t.Errorf("%s = %d, want %d", tc.name, got, tc.want)
			}
		}
	})

	t.Run("all constraints are validated", func(t *testing.T) {
		var unvalidated int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM pg_constraint WHERE connamespace = to_regnamespace(current_schema()) AND NOT convalidated").Scan(&unvalidated); err != nil {
			t.Fatal(err)
		}
		if unvalidated != 0 {
			t.Errorf("unvalidated constraints = %d, want 0", unvalidated)
		}
	})
}
