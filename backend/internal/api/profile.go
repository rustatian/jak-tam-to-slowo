package api

import (
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// trimmedText removes the spaces at the ends of a text. ok reports that the result has 1 to max characters and
// no character that breaks a line or changes the direction of text: card texts are shown to other members of the group.
func trimmedText(s string, max int) (text string, ok bool) {
	text = strings.TrimSpace(s)
	n := utf8.RuneCountInString(text)
	return text, n >= 1 && n <= max && !strings.ContainsFunc(text, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp, unicode.Bidi_Control)
	})
}

var errUserNotFound = errors.New("user not found")

// patchMe changes the profile fields that the body names. A field that the body leaves out keeps its value.
func (s *Server) patchMe(w http.ResponseWriter, r *http.Request) {
	sub := caller(r).userID
	var update MeUpdate
	if !decodeJSON(w, r, &update) {
		return
	}
	if update.DisplayName != nil {
		name, ok := trimmedText(*update.DisplayName, 40)
		if !ok {
			writeJSON(w, http.StatusBadRequest, Error{Message: "displayName must have 1 to 40 characters"})
			return
		}
		update.DisplayName = &name
	}
	if update.Direction != nil && !update.Direction.Valid() {
		writeJSON(w, http.StatusBadRequest, Error{Message: "direction must be ru-pl or pl-ru"})
		return
	}
	ctx := r.Context()
	var me Me
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			"UPDATE users SET display_name = COALESCE($2, display_name), direction = COALESCE($3, direction), reminder = COALESCE($4, reminder) WHERE id = $1",
			sub, update.DisplayName, (*string)(update.Direction), update.Reminder)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errUserNotFound
		}
		var found bool
		me, found, err = readUser(ctx, tx, sub)
		if err == nil && !found {
			return errUserNotFound
		}
		return err
	})
	if errors.Is(err, errUserNotFound) {
		writeJSON(w, http.StatusUnauthorized, Error{Message: "unauthorized"})
		return
	}
	if err != nil {
		serverError(w, r, sub, err)
		return
	}
	writeJSON(w, http.StatusOK, me)
}

// putConsent stores the AI consent time. A second call keeps the first time.
func (s *Server) putConsent(w http.ResponseWriter, r *http.Request) {
	sub := caller(r).userID
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE users SET ai_consent_at = COALESCE(ai_consent_at, now()) WHERE id = $1", sub)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errUserNotFound
		}
		return nil
	})
	if errors.Is(err, errUserNotFound) {
		writeJSON(w, http.StatusUnauthorized, Error{Message: "unauthorized"})
		return
	}
	if err != nil {
		serverError(w, r, sub, err)
		return
	}
	writeNoContent(w)
}

// deleteConsent removes the AI consent.
func (s *Server) deleteConsent(w http.ResponseWriter, r *http.Request) {
	sub := caller(r).userID
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE users SET ai_consent_at = NULL WHERE id = $1", sub)
		return err
	})
	if err != nil {
		serverError(w, r, sub, err)
		return
	}
	writeNoContent(w)
}
