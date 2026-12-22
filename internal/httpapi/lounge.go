package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/agentshell/agentshell/internal/domain"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
)

const (
	loungeDefaultLimit = 50
	loungeMaxLimit     = 200
)

// loungeMessageView ajan mesajına panelin çizeceği renk dizinini ekler.
type loungeMessageView struct {
	domain.LoungeMessage
	Color int `json:"color"`
}

type loungeMemberView struct {
	runtimepkg.LoungeMember
	Color int `json:"color"`
}

// loungeColorKey sahibi bilinmeyen mesajda rengi addan türetir.
func loungeColorKey(m domain.LoungeMessage) string {
	if m.SessionID != "" {
		return m.SessionID
	}
	return m.Nickname
}

// loungeAPI /api/lounge (GET: mesajlar ve etkin ajanlar) ve /api/lounge/messages (POST) ve /api/lounge/names/{sohbet} (PUT, yalnız panel) yollarını sunar. Panelden gelen mesaj kullanıcınındır, diğerleri ajanındır.
func (s *Server) loungeAPI(w http.ResponseWriter, r *http.Request, rest []string) {
	switch {
	case len(rest) == 0:
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 {
			limit = loungeDefaultLimit
		}
		before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		messages, err := s.manager.LoungePage(r.Context(), before, min(limit, loungeMaxLimit))
		if err != nil {
			fail(w, err)
			return
		}
		members, err := s.manager.LoungeMembers(r.Context())
		if err != nil {
			fail(w, err)
			return
		}
		views, memberViews := make([]loungeMessageView, len(messages)), make([]loungeMemberView, len(members))
		for i, m := range messages {
			views[i] = loungeMessageView{LoungeMessage: m, Color: agentColor(loungeColorKey(m))}
		}
		for i, m := range members {
			memberViews[i] = loungeMemberView{LoungeMember: m, Color: agentColor(m.SessionID)}
		}
		writeJSON(w, http.StatusOK, map[string]any{"messages": views, "members": memberViews})
	case len(rest) == 1 && rest[0] == "messages":
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		var input struct {
			Text     string `json:"text"`
			Nickname string `json:"nickname"`
			WorkItem string `json:"work_item"`
			ReplyTo  int64  `json:"reply_to"`
			// Picked panelde adına tıklanan sohbetlerdir.
			Picked []string `json:"picked"`
		}
		if !decode(w, r, &input) {
			return
		}
		msg := domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: input.Text, Nickname: input.Nickname, WorkItem: input.WorkItem, ReplyTo: input.ReplyTo}
		if s.dashboardRequest(r) {
			msg.Kind, msg.Nickname, msg.Targets = domain.LoungeKindUser, "", input.Picked
		}
		id, err := s.manager.PostLounge(r.Context(), msg)
		switch {
		case errors.Is(err, runtimepkg.ErrLoungeInvalid):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, runtimepkg.ErrLoungeBusy):
			writeError(w, http.StatusTooManyRequests, err.Error())
		case err != nil:
			fail(w, err)
		default:
			writeJSON(w, http.StatusCreated, map[string]any{"message_id": id})
		}
	case len(rest) == 2 && rest[0] == "names":
		if r.Method != http.MethodPut {
			method(w)
			return
		}
		if !s.dashboardOnly(w, r) {
			return
		}
		var input struct {
			Name string `json:"name"`
		}
		if !decode(w, r, &input) {
			return
		}
		if err := s.manager.RenameLounge(r.Context(), rest[1], input.Name); errors.Is(err, runtimepkg.ErrLoungeInvalid) {
			writeError(w, http.StatusBadRequest, err.Error())
		} else if err != nil {
			fail(w, err)
		} else {
			writeJSON(w, http.StatusOK, map[string]string{"name": input.Name})
		}
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}
