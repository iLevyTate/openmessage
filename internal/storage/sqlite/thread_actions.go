package sqlite

import (
	"encoding/json"
	"time"
)

// HasDraftSubmission uses the durable intent, not its transient delivery state.
// Uncertain sends and retries belong to the outbox, never to a second button.
func (s *Store) HasDraftSubmission(conversationID, key string) (bool, error) {
	var found bool
	err := s.db.QueryRow(`SELECT EXISTS(
		SELECT 1 FROM conversations c JOIN outbox o ON o.account_id = c.account_id
		WHERE c.conversation_id = ? AND o.conversation_id = c.conversation_id
		  AND o.idempotency_key = ? AND o.kind = 'text')`, conversationID, key).Scan(&found)
	return found, err
}

// MarkGroupLeft keeps history and outbox references intact. A later message
// after rejoining makes the conversation visible again.
func (s *Store) MarkGroupLeft(c Conversation) error {
	now := time.Now().UnixMilli()
	result, err := s.db.Exec(`UPDATE conversations
		SET metadata_json = json_set(metadata_json, '$.local_left_at_ms', MAX(?, last_message_at_ms)),
		    updated_at_ms = MAX(updated_at_ms, ?)
		WHERE conversation_id = ? AND account_id = ? AND remote_conversation_id = ?
		  AND kind = 'group' AND json_type(metadata_json) = 'object'`,
		now, now, c.ConversationID, c.AccountID, c.RemoteConversationID)
	return preferenceResult(c.ConversationID, result, err)
}

func (c Conversation) LeftGroup() bool {
	if c.Kind != ConversationKindGroup {
		return false
	}
	var marker struct {
		At int64 `json:"local_left_at_ms"`
	}
	return json.Unmarshal([]byte(c.MetadataJSON), &marker) == nil && marker.At > 0 && marker.At >= c.LastMessageAtMS
}
