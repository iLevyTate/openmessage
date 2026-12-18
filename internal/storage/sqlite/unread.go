package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// UnreadMessageCount uses the same total order as message paging and migration.
// Receipts can be much later than the message they acknowledge. Only a cursor
// without a message position uses the receipt timestamp as its boundary.
func (s *Store) UnreadMessageCount(accountID, conversationID string) (int, error) {
	var count int
	err := s.db.QueryRow(`
        SELECT count(*) FROM devices d
        LEFT JOIN read_cursors c ON c.device_id = d.device_id AND c.account_id = d.account_id
            AND c.conversation_id = ?1
        LEFT JOIN messages seen ON seen.message_id = c.last_read_message_id
            AND seen.account_id = d.account_id AND seen.conversation_id = ?1
        JOIN messages m ON m.account_id = d.account_id AND m.conversation_id = ?1
            AND m.occurred_at_ms >= COALESCE(seen.occurred_at_ms, c.last_read_at_ms, 0)
        WHERE d.account_id = ?2 AND d.kind = 'local_installation' AND d.is_current = 1 AND d.state = 'active'
            AND m.direction = 'incoming' AND m.state != 'deleted'
            AND (m.occurred_at_ms > COALESCE(seen.occurred_at_ms, c.last_read_at_ms, 0)
                OR m.message_id > seen.message_id)
    `, conversationID, accountID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count unread messages: %w", err)
	}
	return count, nil
}

// MarkConversationRead advances the current local cursor to the last visible
// message. A stale or noncanonical id is a no-op, never a legacy lookup.
// Select and advance under the same write lock to avoid racing new arrivals.
func (s *Store) MarkConversationRead(ctx context.Context, conversationID string, nowMS int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cursor := ReadCursor{ConversationID: conversationID, UpdatedAtMS: nowMS}
	var id string
	err = tx.QueryRowContext(ctx, `
        SELECT m.account_id,d.device_id,m.message_id,max(?2,COALESCE(c.last_read_at_ms,0))
        FROM messages m
        JOIN devices d ON d.account_id=m.account_id AND d.kind='local_installation'
            AND d.is_current=1 AND d.state='active'
        LEFT JOIN read_cursors c ON c.device_id=d.device_id AND c.account_id=m.account_id
            AND c.conversation_id=m.conversation_id
        LEFT JOIN messages seen ON seen.message_id = c.last_read_message_id
            AND seen.account_id = m.account_id AND seen.conversation_id = m.conversation_id
        WHERE m.conversation_id=?1 AND m.state!='deleted'
            AND (m.occurred_at_ms > COALESCE(seen.occurred_at_ms, c.last_read_at_ms, 0)
                OR (m.occurred_at_ms = seen.occurred_at_ms AND m.message_id > seen.message_id))
        ORDER BY m.occurred_at_ms DESC,m.message_id DESC LIMIT 1
    `, conversationID, nowMS).Scan(&cursor.AccountID, &cursor.DeviceID, &id, &cursor.LastReadAtMS)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("resolve latest message: %w", err)
	}
	cursor.LastReadMessageID = &id
	if err := s.upsertReadCursorTx(ctx, tx, cursor); err != nil {
		return err
	}
	return tx.Commit()
}
