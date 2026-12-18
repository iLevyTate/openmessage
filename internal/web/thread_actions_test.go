package web

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/rs/zerolog"

	"github.com/maxghenis/openmessage/internal/bridge"
	"github.com/maxghenis/openmessage/internal/db"
	"github.com/maxghenis/openmessage/internal/storage/sqlite"
	"github.com/maxghenis/openmessage/internal/v2read"
)

func threadActionFixture(t *testing.T, group bool) (*a3Harness, sqlite.Conversation, *V2Options) {
	t.Helper()
	h := newA3Harness(t, true)
	account := sqlite.Account{
		AccountID: "google-primary", BridgeKey: "google_messages",
		Mode: sqlite.AccountModeLive, Enabled: true, ConfigJSON: "{}", CreatedAtMS: 1, UpdatedAtMS: 1,
	}
	c := sqlite.Conversation{
		ConversationID: "opaque", RemoteConversationID: "remote", Kind: sqlite.ConversationKindDirect,
		Title: "Test thread", IsFavorite: true, NotificationMode: sqlite.NotificationModeAll,
		MetadataJSON: "{}", CreatedAtMS: 1, UpdatedAtMS: 1,
	}
	if group {
		account.AccountID, account.BridgeKey = "whatsapp-primary", "whatsmeow"
		h.registry.accountID, h.registry.platform = account.AccountID, bridge.PlatformWhatsApp
		c.Kind, c.RemoteConversationID = sqlite.ConversationKindGroup, "whatsapp:120363000000000001@g.us"
	}
	c.AccountID = account.AccountID
	if err := h.v2.UpsertAccount(account); err != nil {
		t.Fatal(err)
	}
	if err := h.v2.UpsertConversation(c); err != nil {
		t.Fatal(err)
	}
	v2 := &V2Options{Service: h.service, V2Store: h.v2, Registry: h.registry}
	h.handler = APIHandlerWithOptions(h.legacy, nil, zerolog.Nop(), nil, APIOptions{
		V2Primary: true, V2: v2, Reads: v2read.New(h.v2),
		LeaveWhatsAppGroup: func(string) error {
			t.Fatal("legacy leave invoked")
			return nil
		},
	})
	return h, c, v2
}

func TestPrimaryDraftRequiresDisplayedRevisionAndSubmitsOnce(t *testing.T) {
	h, c, _ := threadActionFixture(t, false)
	d := db.Draft{DraftID: "test", ConversationID: c.ConversationID, Body: "original", CreatedAt: 42}
	if err := h.legacy.UpsertDraft(&d); err != nil {
		t.Fatal(err)
	}
	send := func(body string) a3HTTPResponse {
		return h.request(t, http.MethodPost, "/api/v1/outbox/drafts", "application/json", []byte(body))
	}
	visible := func() int {
		r := h.request(t, http.MethodGet, "/api/drafts?conversation_id=opaque", "", nil)
		assertA3Status(t, r, http.StatusOK)
		return len(decodeA3JSON[[]db.Draft](t, r.body))
	}
	const payload = `{"draft_id":"test","conversation_id":"opaque","created_at":42,"body":"edited"}`
	assertA3Status(t, send(`{"draft_id":"test","conversation_id":"other","created_at":42,"body":"edited"}`), http.StatusConflict)
	assertA3Status(t, send(`{"draft_id":"test","conversation_id":"opaque","created_at":41,"body":"edited"}`), http.StatusConflict)
	h.registry.accountID = "different"
	assertA3Status(t, send(payload), http.StatusConflict)
	h.registry.accountID = c.AccountID
	if visible() != 1 {
		t.Fatal("failed send removed draft")
	}
	first := send(payload)
	assertA3Status(t, first, http.StatusOK)
	second := send(payload)
	assertA3Status(t, second, http.StatusOK)
	a, b := decodeA3JSON[v1SubmissionResponse](t, first.body), decodeA3JSON[v1SubmissionResponse](t, second.body)
	if a.OutboxID == "" || a.OutboxID != b.OutboxID || !b.Deduplicated || visible() != 0 {
		t.Fatalf("draft replay = %+v, %+v", a, b)
	}
	if got, err := h.legacy.GetDraft(d.DraftID); err != nil || got == nil || *got != d {
		t.Fatalf("legacy draft changed: %+v, %v", got, err)
	}
}

func TestPrimaryLeaveRequiresCurrentWhatsAppGroupAndRemoteSuccess(t *testing.T) {
	h, c, opts := threadActionFixture(t, true)
	n := 0
	opts.LeaveWhatsAppGroup = func(_ context.Context, a sqlite.Account, remote string) error {
		n++
		if a.AccountID != c.AccountID || remote != c.RemoteConversationID {
			t.Fatalf("incorrect group: %s %s", a.AccountID, remote)
		}
		if n == 1 {
			return errors.New("synthetic offline")
		}
		return nil
	}
	leave := func() a3HTTPResponse {
		return h.request(t, http.MethodPost, "/api/whatsapp/leave-group", "application/json", []byte(`{"conversation_id":"opaque"}`))
	}
	list := func(want int) {
		t.Helper()
		rows, err := v2read.New(h.v2).ListConversations(10)
		if err != nil || len(rows) != want {
			t.Fatalf("got %d conversations, %v; want %d", len(rows), err, want)
		}
	}
	h.registry.accountID = "different"
	assertA3Status(t, leave(), http.StatusConflict)
	h.registry.accountID = c.AccountID
	c.Kind = sqlite.ConversationKindDirect
	if err := h.v2.UpsertConversation(c); err != nil {
		t.Fatal(err)
	}
	assertA3Status(t, leave(), http.StatusConflict)
	c.Kind = sqlite.ConversationKindGroup
	if err := h.v2.UpsertConversation(c); err != nil {
		t.Fatal(err)
	}
	assertA3Status(t, leave(), http.StatusBadGateway)
	list(1)
	assertA3Status(t, leave(), http.StatusOK)
	list(0)
	if err := h.v2.UpsertIngestedConversation(c); err != nil {
		t.Fatal(err)
	}
	list(0)
	assertA3Status(t, leave(), http.StatusConflict)
	if n != 2 {
		t.Fatalf("got %d remote calls, want two", n)
	}
	if saved, err := h.v2.GetConversation(c.ConversationID); err != nil || !saved.IsFavorite {
		t.Fatalf("lost local history or preferences: %+v, %v", saved, err)
	}
}
