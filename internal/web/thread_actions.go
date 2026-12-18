package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/maxghenis/openmessage/internal/bridge"
	"github.com/maxghenis/openmessage/internal/db"
	"github.com/maxghenis/openmessage/internal/storage/sqlite"
	"github.com/maxghenis/openmessage/internal/v2keys"
	"github.com/maxghenis/openmessage/internal/v2wire"
)

// The draft store is read-only for these actions. Bind the outbox intent to
// the displayed revision, even when the user edits the body or retries.
func draftIntent(d *db.Draft) string {
	return "internal/draft/" + v2keys.DeriveID("draft", d.ConversationID, fmt.Sprintf("%d/%s", d.CreatedAt, d.DraftID))
}

func (a *v1API) unsentDrafts(drafts []*db.Draft) ([]*db.Draft, error) {
	if a.v2 == nil || a.v2.V2Store == nil {
		return nil, fmt.Errorf("v2 outbox unavailable")
	}
	visible := drafts[:0]
	for _, d := range drafts {
		sent, err := a.v2.V2Store.HasDraftSubmission(d.ConversationID, draftIntent(d))
		if err != nil {
			return nil, err
		}
		if !sent {
			visible = append(visible, d)
		}
	}
	return visible, nil
}

// Use only the canonical v2 ID. Never guess a recipient from a legacy or
// remote ID, or fall back to another connected account.
func (a *v1API) actionTarget(id string) (sqlite.Conversation, sqlite.Account, bridge.Platform, bool) {
	c, err := a.v2.V2Store.GetConversation(id)
	if err != nil || c.LeftGroup() {
		return c, sqlite.Account{}, "", false
	}
	account, err := a.v2.V2Store.GetAccount(c.AccountID)
	snap, ok := a.v2.Registry.Snapshot(c.AccountID)
	return c, account, snap.Platform, err == nil && account.Enabled && account.Mode == sqlite.AccountModeLive &&
		ok && snap.AccountID == account.AccountID
}

func (a *v1API) submitDraft(w http.ResponseWriter, r *http.Request) {
	if !a.enabled(w) || !a.submitDependenciesAvailable(w) {
		return
	}
	if !a.primary || a.legacy == nil {
		httpError(w, "v2 primary drafts unavailable", http.StatusConflict)
		return
	}
	var req struct {
		ConversationID string `json:"conversation_id"`
		DraftID        string `json:"draft_id"`
		CreatedAt      int64  `json:"created_at"`
		Body           string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DraftID == "" || req.ConversationID == "" || strings.TrimSpace(req.Body) == "" {
		httpError(w, "draft, conversation and message required", http.StatusBadRequest)
		return
	}
	d, err := a.legacy.GetDraft(req.DraftID)
	if err != nil {
		httpError(w, "cannot read draft", http.StatusInternalServerError)
		return
	}
	if d == nil || d.ConversationID != req.ConversationID || d.CreatedAt != req.CreatedAt {
		httpError(w, "draft changed, refresh the thread", http.StatusConflict)
		return
	}
	if _, _, _, ok := a.actionTarget(d.ConversationID); !ok {
		httpError(w, "draft account unavailable", http.StatusConflict)
		return
	}
	submission, err := v2wire.SubmitTextV2(r.Context(), a.nativeDeps(), v2wire.TextInput{
		ConversationID: d.ConversationID, Body: req.Body, IdempotencyKey: draftIntent(d),
	})
	if err != nil {
		a.writeError(w, err)
		return
	}
	writeJSON(w, submissionResponse(submission))
}

func (a *v1API) leaveWhatsAppGroup(w http.ResponseWriter, r *http.Request, id string) bool {
	if a.v2 == nil || a.v2.V2Store == nil || a.v2.Registry == nil || a.v2.LeaveWhatsAppGroup == nil {
		httpError(w, "WhatsApp group leave unavailable", http.StatusServiceUnavailable)
		return false
	}
	if !a.groupLeaveMu.TryLock() {
		httpError(w, "group leave already in progress", http.StatusConflict)
		return false
	}
	defer a.groupLeaveMu.Unlock()
	c, account, platform, ok := a.actionTarget(id)
	if !ok || platform != bridge.PlatformWhatsApp || account.BridgeKey != "whatsmeow" || c.Kind != sqlite.ConversationKindGroup {
		httpError(w, "active WhatsApp group required", http.StatusConflict)
		return false
	}
	if err := a.v2.LeaveWhatsAppGroup(r.Context(), account, c.RemoteConversationID); err != nil {
		httpError(w, err.Error(), http.StatusBadGateway)
		return false
	}
	if err := a.v2.V2Store.MarkGroupLeft(c); err != nil {
		httpError(w, "Left WhatsApp group but could not hide the local thread.", http.StatusInternalServerError)
		return false
	}
	return true
}
