package ingest

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/maxghenis/openmessage/internal/bridge"
)

type incomingNotice struct {
	thread, id string
	mentionsMe bool
}
type incomingRecorder []incomingNotice

func (r *incomingRecorder) PublishIncomingMessage(thread, id string, mentionsMe bool) {
	*r = append(*r, incomingNotice{thread, id, mentionsMe})
}

func TestIncomingNoticesOnlyForNewLiveRows(t *testing.T) {
	decoder := i01DecoderFunc(func(_ context.Context, record bridge.RawIngressRecord) ([]bridge.Event, error) {
		remote := string(record.Payload)
		events := i01OutgoingMessageEvents(remote, "synthetic "+remote, "")
		m := events[0].Message
		if remote != "outgoing" {
			m.Direction = "incoming"
		}
		m.FromHistory = remote == "history"
		m.MentionsMe = remote != "ordinary"
		return events, nil
	})
	h := i01NewHarness(t, decoder, nil)
	var notices incomingRecorder
	i01MustAppend(t, h.sink, i01IngressRecord("queued", []byte("recovered")))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.worker.RunWithIncoming(ctx, &notices) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	for !h.worker.Running() {
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		runtime.Gosched()
	}
	if err := h.worker.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"ordinary", "mention", "mention", "outgoing", "history"} {
		i01MustAppend(t, h.sink, i01IngressRecord(key, []byte(key)))
		if err := h.worker.Sync(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(notices) != 2 {
		t.Fatalf("got notices %+v, want ordinary and mention only", notices)
	}
	for i, remote := range []string{"ordinary", "mention"} {
		row, err := i01GetMessage(h.messages, remote)
		if err != nil {
			t.Fatal(err)
		}
		if notices[i] != (incomingNotice{row.ConversationID, row.MessageID, i == 1}) {
			t.Fatalf("incorrect message key or mention: %+v", notices[i])
		}
	}
}
