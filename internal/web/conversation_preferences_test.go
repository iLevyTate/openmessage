package web

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maxghenis/openmessage/internal/db"
	"github.com/maxghenis/openmessage/internal/storage/sqlite"
	"github.com/maxghenis/openmessage/internal/v2read"
	"github.com/maxghenis/openmessage/internal/v2wire"
)

func TestV2PrimaryPreferencesOnlyChangeServingConversation(t *testing.T) {
	v2, err := sqlite.Open(filepath.Join(t.TempDir(), "v2.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = v2.Close() })
	conv, err := v2wire.EnsureConversation(v2, v2wire.ConversationSeed{
		Platform: "sms", RemoteConversationID: "remote-test",
		Participants: []v2wire.ParticipantSeed{{Raw: "+12025550100", IsSelf: true}, {Raw: "+12025550101", Name: "Taylor"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	id := conv.ConversationID
	ts := newTestServerWithOptions(t, APIOptions{V2Primary: true, V2: &V2Options{V2Store: v2}, Reads: v2read.New(v2)})
	// The legacy row deliberately collides with the canonical ID.
	if err := ts.store.UpsertConversation(&db.Conversation{ConversationID: id, Name: "Legacy", SourcePlatform: "sms"}); err != nil {
		t.Fatal(err)
	}
	patch := func(key, action, body string, want int) db.Conversation {
		t.Helper()
		req, err := http.NewRequest(http.MethodPatch, ts.server.URL+"/api/conversations/"+key+"/"+action, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := ts.server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("PATCH %s: got %d, want %d", action, resp.StatusCode, want)
		}
		var c db.Conversation
		if want == 200 {
			if err := json.NewDecoder(resp.Body).Decode(&c); err != nil {
				t.Fatal(err)
			}
			if c.ConversationID != id || c.Name == "Legacy" {
				t.Fatal("wrong conversation returned")
			}
		}
		return c
	}
	if !patch(id, "favorite", `{"favorite":true}`, 200).IsFavorite {
		t.Fatal("favorite did not persist")
	}
	for _, mode := range []string{"all", "mentions", "muted"} {
		c := patch(id, "notification-mode", `{"notification_mode":" `+mode+` "}`, 200)
		if c.NotificationMode != mode || !c.IsFavorite {
			t.Fatalf("lost preference for %s", mode)
		}
	}
	patch(id, "notification-mode", `{"notification_mode":"loud"}`, 400)
	patch(id, "favorite", `{"favorite":null}`, 400)
	patch("remote-test", "favorite", `{"favorite":false}`, 404)
	patch("missing", "notification-mode", `{"notification_mode":"all"}`, 404)
	// Incoming metadata may have been read before the user changed the settings.
	stale, err := v2.GetConversation(id)
	if err != nil {
		t.Fatal(err)
	}
	stale.NotificationMode, stale.IsFavorite, stale.Title = sqlite.NotificationModeAll, false, "Updated"
	if err := v2.UpsertIngestedConversation(stale); err != nil {
		t.Fatal(err)
	}
	row, err := v2.GetConversation(id)
	if err != nil || !row.IsFavorite || row.NotificationMode != sqlite.NotificationModeMuted || row.Title != "Updated" {
		t.Fatalf("incorrect persisted settings: %v", err)
	}
	legacy, err := ts.store.GetConversation(id)
	if err != nil || legacy.IsFavorite || legacy.NotificationMode != db.NotificationModeAll {
		t.Fatalf("legacy row changed: %v", err)
	}
	if patch(id, "favorite", `{"favorite":false}`, 200).IsFavorite {
		t.Fatal("failed to clear favorite")
	}
}

func TestV2PrimaryPreferencesFailClosed(t *testing.T) {
	v2, err := sqlite.Open(filepath.Join(t.TempDir(), "v2.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = v2.Close() })
	for _, opts := range []APIOptions{
		{V2Primary: true},
		{V2Primary: true, V2: &V2Options{}, Reads: v2read.New(v2)},
		{V2Primary: true, V2: &V2Options{V2Store: v2}},
	} {
		ts := newTestServerWithOptions(t, opts)
		if err := ts.store.UpsertConversation(&db.Conversation{ConversationID: "legacy", SourcePlatform: "sms"}); err != nil {
			t.Fatal(err)
		}
		for action, body := range map[string]string{"favorite": `{"favorite":true}`, "notification-mode": `{"notification_mode":"muted"}`} {
			resp, err := ts.server.Client().Post(ts.server.URL+"/api/conversations/legacy/"+action, "application/json", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusServiceUnavailable {
				t.Fatalf("POST %s: got %d, expected 503", action, resp.StatusCode)
			}
		}
		row, err := ts.store.GetConversation("legacy")
		if err != nil || row.IsFavorite || row.NotificationMode != db.NotificationModeAll {
			t.Fatalf("legacy row changed: %v", err)
		}
	}
}
