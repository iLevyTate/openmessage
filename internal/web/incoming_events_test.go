package web

import (
	"encoding/json"
	"testing"
	"time"
)

func TestIncomingMessageEventsBindMentionToOneRow(t *testing.T) {
	broker := NewEventBroker()
	id, ch := broker.Subscribe()
	defer broker.Unsubscribe(id)
	broker.PublishIncomingMessage("thread", "one", true)
	broker.PublishIncomingMessage("thread", "two", false)
	for _, want := range []StreamEvent{{Type: EventTypeMessages, ConversationID: "thread", MessageID: "one", MentionsMe: true}, {Type: EventTypeMessages, ConversationID: "thread", MessageID: "two"}} {
		select {
		case got := <-ch:
			if got != want {
				t.Fatalf("received %+v, want %+v", got, want)
			}
			data, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			for key := range fields {
				switch key {
				case "type", "conversation_id", "message_id", "mentions_me":
				default:
					t.Fatalf("unexpected event data %q", key)
				}
			}
		case <-time.After(3 * time.Second):
			t.Fatal("lost notification when two arrivals shared a thread")
		}
	}
}
