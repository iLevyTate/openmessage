package sqlite

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// SetConversationFavorite updates just this local preference on the canonical
// v2 row. Do not upsert a snapshot: a concurrent ingest may have changed it.
func (s *Store) SetConversationFavorite(id string, favorite bool) error {
	result, err := s.db.Exec("UPDATE conversations SET is_favorite = ?, updated_at_ms = MAX(updated_at_ms, ?) WHERE conversation_id = ?", favorite, time.Now().UnixMilli(), id)
	return preferenceResult(id, result, err)
}

// SetConversationNotificationMode uses the same values as the legacy API.
func (s *Store) SetConversationNotificationMode(id, mode string) error {
	policy := NotificationMode(strings.ToLower(strings.TrimSpace(mode)))
	switch policy {
	case NotificationModeAll, NotificationModeMuted, NotificationModeMentions:
	default:
		return fmt.Errorf("invalid notification mode %q", mode)
	}
	result, err := s.db.Exec("UPDATE conversations SET notification_mode = ?, updated_at_ms = MAX(updated_at_ms, ?) WHERE conversation_id = ?", policy, time.Now().UnixMilli(), id)
	return preferenceResult(id, result, err)
}

func preferenceResult(id string, result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return notFound("conversation", id)
	}
	return nil
}
