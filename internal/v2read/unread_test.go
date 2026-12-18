package v2read

import (
	"context"
	"testing"

	"github.com/maxghenis/openmessage/internal/storage/sqlite"
)

func TestUnreadCountsFollowLocalMessagePosition(t *testing.T) {
	store, messages, source := openSourceTestStore(t)
	for _, account := range []string{"a", "b"} {
		seedSourceAccount(t, store, account, "google_messages")
		seedSourceConversation(t, store, sqlite.Conversation{
			ConversationID: account + "-thread", AccountID: account, RemoteConversationID: "shared",
			Kind: sqlite.ConversationKindDirect, NotificationMode: sqlite.NotificationModeAll, IsFavorite: true,
		})
		for _, suffix := range []string{"-old", "-local"} {
			if err := store.UpsertDevice(sqlite.Device{
				AccountID: account, DeviceID: account + suffix, Kind: sqlite.DeviceKindLocalInstallation,
				IsCurrent: suffix == "-local", State: sqlite.DeviceStateActive, CreatedAtMS: 1, UpdatedAtMS: 1,
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	insert := func(account, key string, at int64, direction sqlite.MessageDirection, state sqlite.MessageState) {
		t.Helper()
		importSourceMessage(t, messages, sqlite.Message{MessageID: account + key, ConversationID: account + "-thread", AccountID: account, RemoteMessageID: key, OccurredAtMS: at, Direction: direction, State: state, Body: key})
	}
	check := func(account string, want int) {
		t.Helper()
		c, err := source.GetConversation(account + "-thread")
		if err != nil {
			t.Fatal(err)
		}
		if !c.IsFavorite || c.UnreadCount != want {
			t.Fatalf("account %s unread = %d, want %d, favorite=%v", account, c.UnreadCount, want, c.IsFavorite)
		}
	}
	const incoming = sqlite.MessageDirectionIncoming
	const active = sqlite.MessageStateActive
	insert("a", "01", 100, incoming, active)
	insert("a", "02", 100, incoming, sqlite.MessageStateEdited)
	insert("a", "03", 101, sqlite.MessageDirectionOutgoing, active)
	insert("a", "04", 102, incoming, sqlite.MessageStateDeleted)
	insert("b", "01", 100, incoming, active)
	cursor := sqlite.ReadCursor{AccountID: "a", ConversationID: "a-thread", DeviceID: "a-old", LastReadAtMS: 999, UpdatedAtMS: 999}
	if err := store.UpsertReadCursor(cursor); err != nil {
		t.Fatal(err)
	}
	check("a", 2)
	check("b", 1)
	cursor.DeviceID = "a-local"
	cursor.LastReadMessageID = stringPointer("a01")
	if err := store.UpsertReadCursor(cursor); err != nil {
		t.Fatal(err)
	}
	check("a", 1)
	// A clock adjustment cannot regress the cursor or suppress a new message
	// whose transport timestamp is earlier than the receipt time.
	if err := store.MarkConversationRead(context.Background(), "a-thread", 200); err != nil {
		t.Fatal(err)
	}
	check("a", 0)
	row, err := store.GetReadCursor("a-local", "a-thread")
	if err != nil || row.LastReadMessageID == nil || *row.LastReadMessageID != "a03" || row.LastReadAtMS != 999 {
		t.Fatalf("cursor=%+v, err=%v", row, err)
	}
	insert("a", "05", 101, incoming, active)
	insert("a", "00", 99, incoming, active)
	check("a", 1)
	check("b", 1)
	cursor.AccountID, cursor.DeviceID, cursor.ConversationID = "b", "b-local", "b-thread"
	cursor.LastReadMessageID, cursor.LastReadAtMS = nil, 100
	if err := store.UpsertReadCursor(cursor); err != nil {
		t.Fatal(err)
	}
	check("b", 0)
	insert("b", "02", 101, incoming, active)
	check("b", 1)
}
