package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/events"
	"github.com/agentshell/agentshell/internal/pdf"
	runtimepkg "github.com/agentshell/agentshell/internal/runtime"
	"github.com/agentshell/agentshell/internal/store"
)

const (
	loungeDefaultLimit = 50
	loungeMaxLimit     = 200
	// loungeNoticeTitleMax bildirim başlığının en uzun hâlidir.
	loungeNoticeTitleMax = 80
	// loungeAnswers okunmamış sayısı için verilen son cevap sayısıdır.
	loungeAnswers = 50
)

// loungeMessageView ajan mesajına panelin çizeceği renk dizinini ekler.
type loungeMessageView struct {
	domain.LoungeMessage
	Color int `json:"color"`
	// Block durdurulan Slack mesajının metinleridir; yalnız panele gider.
	Block *runtimepkg.SendBlock `json:"block,omitempty"`
}

type loungeMemberView struct {
	runtimepkg.LoungeMember
	Color int `json:"color"`
	// StatusNote ve NextStep ajanın maddesinin kaydıdır; uzun olabildiği için yalnız panele gider.
	StatusNote string `json:"status_note,omitempty"`
	NextStep   string `json:"next_step,omitempty"`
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
		panel := s.dashboardRequest(r)
		// ?only=waiting Mac uygulamasının çentikteki adası içindir: her olayda sorar, panelin geri kalanı hesaplanmaz.
		if panel && r.URL.Query().Get("only") == "waiting" {
			asks, asksErr := s.manager.UserAsks(r.Context())
			if asksErr != nil {
				fail(w, asksErr)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"asks": asks})
			return
		}
		members, err := s.manager.LoungeMembers(r.Context())
		if err != nil {
			fail(w, err)
			return
		}
		var messages []domain.LoungeMessage
		done, query := r.URL.Query().Get("done") == "1", strings.TrimSpace(r.URL.Query().Get("q"))
		if done && query != "" {
			messages, err = s.manager.SearchLoungeDone(r.Context(), query)
		} else {
			messages, err = s.manager.LoungeFeed(r.Context(), before, min(limit, loungeMaxLimit), done)
		}
		if err != nil {
			fail(w, err)
			return
		}
		views, memberViews := make([]loungeMessageView, len(messages)), make([]loungeMemberView, len(members))
		for i, m := range messages {
			if !panel {
				m.Text = s.manager.LoungeTextForAgent(m, domain.LoungeMaxText)
				if m.Page != nil {
					m.Page.Preview = "" // ajan şemayı isterse read_lounge_page ile okur
				}
			}
			views[i] = loungeMessageView{LoungeMessage: m, Color: agentColor(loungeColorKey(m))}
		}
		for i, m := range members {
			if !panel {
				m.Approval = nil // komut metni başka ajanlara gitmez
			}
			memberViews[i] = loungeMemberView{LoungeMember: m, Color: agentColor(m.SessionID)}
		}
		out := map[string]any{"messages": views, "members": memberViews}
		if panel {
			for i, m := range members {
				if item, itemErr := s.store.WorkItem(r.Context(), m.WorkItem); m.WorkItem != "" && itemErr == nil {
					memberViews[i].StatusNote, memberViews[i].NextStep = item.StatusNote, item.NextStep
				}
			}
		}
		// Kartlarda başkalarının Slack mesajları vardır: Meydan'ı okuyan ajanlara gitmez, yalnız panel görür.
		if panel {
			replies, repliesErr := s.manager.Replies(r.Context())
			if repliesErr != nil {
				fail(w, repliesErr)
				return
			}
			questions, questionErr := s.store.OpenQuestions(r.Context())
			if questionErr != nil {
				fail(w, questionErr)
				return
			}
			blocks, blockErr := s.manager.SendBlocks(r.Context())
			if blockErr != nil {
				fail(w, blockErr)
				return
			}
			for i := range views {
				if block, ok := blocks[views[i].ID]; ok {
					views[i].Block = &block
				}
			}
			// Panelde çalışan sohbetin VS Code sekmesi yoktur: orada cevap olağan yoldan gider.
			inPanel := func(q *domain.LoungeQuestion, sessionID string) {
				if q == nil || q.SayInChat == "" {
					return
				}
				if session, sessionErr := s.store.AgentSession(r.Context(), sessionID); sessionErr == nil && session.WebRun {
					q.SayInChat = ""
				}
			}
			for i := range views {
				inPanel(views[i].Question, views[i].SessionID)
			}
			questionViews := make([]loungeMessageView, len(questions))
			for i, m := range questions {
				inPanel(m.Question, m.SessionID)
				questionViews[i] = loungeMessageView{LoungeMessage: m, Color: agentColor(loungeColorKey(m))}
				if block, ok := blocks[m.ID]; ok {
					questionViews[i].Block = &block
				}
			}
			out["questions"], out["open_chats"] = questionViews, s.manager.MissingChats(members)
			closed, closedErr := s.manager.ClosedChats(r.Context())
			if closedErr != nil {
				fail(w, closedErr)
				return
			}
			closedViews := make([]loungeMemberView, len(closed))
			for i, m := range closed {
				closedViews[i] = loungeMemberView{LoungeMember: m, Color: agentColor(m.SessionID)}
			}
			out["closed"] = closedViews
			out["replies"], out["mac_notifications"], out["has_notifier"] = replies, s.store.MacNotifications(r.Context()), s.manager.HasNotifier()
			followUps, followErr := s.manager.FollowUps(r.Context(), "")
			if followErr != nil {
				fail(w, followErr)
				return
			}
			out["follow_ups"], out["follow_ups_paused"] = followUps, s.store.FollowUpsPaused(r.Context())
			if out["reminders"], err = s.store.Reminders(r.Context()); err != nil {
				fail(w, err)
				return
			}
			if out["reviews"], err = s.store.Reviews(r.Context(), false); err != nil {
				fail(w, err)
				return
			}
			if out["reviews_seen"], err = s.store.Reviews(r.Context(), true); err != nil {
				fail(w, err)
				return
			}
			out["watchers"] = s.manager.Watchers()
			if out["answers"], err = s.store.AnswersToUser(r.Context(), loungeAnswers); err != nil {
				fail(w, err)
				return
			}
			if seen := s.store.UserSeen(r.Context()); seen.UpTo > 0 {
				out["seen"] = seen
			}
			if out["done_count"], err = s.store.LoungeDoneCount(r.Context()); err != nil {
				fail(w, err)
				return
			}
			if out["page_count"], err = s.store.LoungePageCount(r.Context()); err != nil {
				fail(w, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, out)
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
			// Picked panelde @ ile seçilen sohbetlerdir.
			Picked []string `json:"picked"`
			// SessionID komut satırının çalıştığı sohbettir.
			SessionID string `json:"session_id"`
			// Page ajanın eklediği ya da güncellediği sayfadır; panelden sayfa yazılmaz.
			Page *domain.LoungePageInput `json:"page"`
			// Notify doluysa ajanın mesajı bu başlıkla bildirim olarak da gösterilir.
			Notify string `json:"notify"`
			// Options doluysa ajanın mesajı bu düğmelerle bir soru kartı olur.
			Options []string `json:"options"`
			// News nöbetçinin bir işi ilerleten haberidir; bekleyen sohbeti uyandırır.
			News bool `json:"news"`
			// SayInChat bkz. domain.LoungeQuestion.
			SayInChat string `json:"say_in_chat"`
		}
		if !decode(w, r, &input) {
			return
		}
		msg := domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: input.Text, Nickname: input.Nickname, WorkItem: input.WorkItem, ReplyTo: input.ReplyTo}
		if s.dashboardRequest(r) {
			msg.Kind, msg.Nickname, msg.Targets, input.Page = domain.LoungeKindUser, "", input.Picked, nil
		} else if len(input.Options) > 0 {
			msg.Question = &domain.LoungeQuestion{Options: input.Options, SayInChat: input.SayInChat}
			input.Notify = "" // soru kartı zaten bildirilir
		}
		if _, watcher := domain.WatcherOf(input.SessionID); input.News && msg.Kind == domain.LoungeKindAgent {
			if !watcher { // sohbetler birbirini uyandıramaz: iki ajan sonsuza dek birbirini çalıştırabilirdi
				writeError(w, http.StatusBadRequest, "news yalnız nöbetçi içindir")
				return
			}
			msg.EventKind = domain.EventKindNews
		}
		input.Notify = strings.Join(strings.Fields(input.Notify), " ")
		if utf8.RuneCountInString(input.Notify) > loungeNoticeTitleMax {
			writeError(w, http.StatusBadRequest, "notify en çok 80 karakter olmalı")
			return
		}
		posted, err := s.manager.PostLoungePage(r.Context(), msg, input.Page)
		switch {
		case errors.Is(err, runtimepkg.ErrLoungeInvalid):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, runtimepkg.ErrLoungeBusy):
			writeError(w, http.StatusTooManyRequests, err.Error())
		case errors.Is(err, store.ErrPageChanged):
			writeError(w, http.StatusConflict, err.Error())
		case err != nil:
			fail(w, err)
		default:
			if msg.Kind == domain.LoungeKindAgent && input.SessionID != "" && r.Header.Get(mcpClientHeader) == "" { // MCP ve kayıtlı HTTP isteği başka sohbetin adını veremez
				// Bildirimleri izleyici sohbetler gönderir: konu, sohbetin o anki maddesi değildir.
				s.manager.ClaimLoungePost(r.Context(), posted.ID, input.SessionID, input.Notify == "")
			}
			out := map[string]any{"message_id": posted.ID}
			if posted.Page != nil {
				out["page_id"], out["page_version"] = posted.Page.ID, posted.Page.Version
			}
			if input.Notify != "" && msg.Kind == domain.LoungeKindAgent {
				out["shown_by"] = s.manager.NotifyMessage(r.Context(), input.Notify, posted)
			}
			writeJSON(w, http.StatusCreated, out)
		}
	case len(rest) == 1 && rest[0] == "done":
		if r.Method != http.MethodPut {
			method(w)
			return
		}
		var input struct {
			IDs  []int64 `json:"ids"`
			Undo bool    `json:"undo"`
			// SessionID komut satırının çalıştığı sohbettir.
			SessionID string `json:"session_id"`
		}
		if !decode(w, r, &input) {
			return
		}
		if len(input.IDs) == 0 || len(input.IDs) > loungeMaxLimit {
			writeError(w, http.StatusBadRequest, "ids 1-200 mesaj kimliği olmalı")
			return
		}
		if r.Header.Get(mcpClientHeader) != "" { // MCP ve kayıtlı HTTP isteği başka sohbetin adını veremez
			input.SessionID = ""
		}
		result, err := s.manager.MarkLoungeDone(r.Context(), input.IDs, input.Undo, input.SessionID, s.dashboardRequest(r))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	case len(rest) == 2 && rest[0] == "messages":
		if r.Method != http.MethodDelete {
			method(w)
			return
		}
		if !s.dashboardOnly(w, r) {
			return
		}
		id, _ := strconv.ParseInt(rest[1], 10, 64)
		if err := s.store.DeleteLoungeMessage(r.Context(), id); err != nil {
			fail(w, err)
			return
		}
		s.manager.DropLoungeText(id)
		s.bus.Publish(events.Event{Type: "lounge", Data: map[string]any{"id": 0}})
		w.WriteHeader(http.StatusNoContent)
	case len(rest) == 1 && rest[0] == "settings":
		if r.Method != http.MethodPut {
			method(w)
			return
		}
		if !s.dashboardOnly(w, r) {
			return
		}
		var input struct {
			MacNotifications bool `json:"mac_notifications"`
		}
		if !decode(w, r, &input) {
			return
		}
		if err := s.store.SetMacNotifications(r.Context(), input.MacNotifications); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, input)
	case len(rest) == 1 && rest[0] == "seen":
		if r.Method != http.MethodPut {
			method(w)
			return
		}
		if !s.dashboardOnly(w, r) {
			return
		}
		var input domain.UserSeen
		if !decode(w, r, &input) {
			return
		}
		if input.UpTo <= 0 || len(input.Missed) > store.LoungeRetention {
			writeError(w, http.StatusBadRequest, "up_to sıfırdan büyük olmalı")
			return
		}
		changed, err := s.store.AddUserSeen(r.Context(), input)
		if err != nil {
			fail(w, err)
			return
		}
		if changed {
			s.bus.Publish(events.Event{Type: "lounge", Data: map[string]any{"id": 0}})
		}
		w.WriteHeader(http.StatusNoContent)
	case len(rest) == 1 && rest[0] == "try-notice":
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		shown, err := s.manager.TryNotice(r.Context())
		if errors.Is(err, runtimepkg.ErrLoungeInvalid) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"shown_by": shown})
	case len(rest) == 1 && rest[0] == "wait":
		s.loungeWait(w, r)
	case len(rest) <= 2 && rest[0] == "pages":
		s.loungePages(w, r, rest[1:])
	case len(rest) == 3 && rest[0] == "pages" && rest[2] == "pdf":
		s.loungePagePDF(w, r, rest[1])
	case len(rest) == 3 && rest[0] == "questions" && rest[2] == "answer":
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		if !s.dashboardOnly(w, r) {
			return
		}
		var input struct {
			Text string `json:"text"`
		}
		if !decode(w, r, &input) {
			return
		}
		id, _ := strconv.ParseInt(rest[1], 10, 64)
		answer, err := s.manager.AnswerQuestion(r.Context(), id, input.Text)
		switch {
		case errors.Is(err, runtimepkg.ErrLoungeInvalid):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, store.ErrConflict):
			writeError(w, http.StatusConflict, err.Error())
		case err != nil:
			fail(w, err)
		default:
			writeJSON(w, http.StatusOK, map[string]int64{"message_id": answer})
		}
	case len(rest) >= 1 && rest[0] == "replies":
		s.loungeReplies(w, r, rest[1:])
	case len(rest) == 1 && rest[0] == "chats":
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		if !s.dashboardOnly(w, r) { // sohbet adları ajanlara gitmez
			return
		}
		chats, err := s.manager.ChatChoices(r.Context())
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"chats": chats})
	case len(rest) == 2 && rest[0] == "members":
		if r.Method != http.MethodPost {
			method(w)
			return
		}
		if !s.dashboardOnly(w, r) {
			return
		}
		opened, err := s.manager.AddChat(r.Context(), rest[1])
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"opened": opened})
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

// loungePages /api/lounge/pages (GET ?key=: içeriksiz liste) ve /api/lounge/pages/{id} (GET ?version=, DELETE yalnız panel) yollarını sunar.
func (s *Server) loungePages(w http.ResponseWriter, r *http.Request, rest []string) {
	if len(rest) == 0 {
		if r.Method != http.MethodGet {
			method(w)
			return
		}
		pages, err := s.store.LoungePages(r.Context(), domain.NormalizeWorkItemKey(r.URL.Query().Get("key")))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"pages": pages})
		return
	}
	id, _ := strconv.ParseInt(rest[0], 10, 64)
	switch r.Method {
	case http.MethodGet:
		version, _ := strconv.Atoi(r.URL.Query().Get("version"))
		page, err := s.store.LoungePage(r.Context(), id, version)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
	case http.MethodDelete:
		if !s.dashboardOnly(w, r) {
			return
		}
		if err := s.store.DeleteLoungePage(r.Context(), id); err != nil {
			fail(w, err)
			return
		}
		s.bus.Publish(events.Event{Type: "lounge", Data: map[string]any{"id": 0}})
		w.WriteHeader(http.StatusNoContent)
	default:
		method(w)
	}
}

const (
	pdfMaxHTML = 16 << 20
	// pdfKeep hazırlanan dosyanın indirilmek için beklediği süredir.
	pdfKeep = 10 * time.Minute
)

// loungePagePDF POST /api/lounge/pages/{id}/pdf: panelin çizdiği sayfayı (gövde HTML) PDF'e çevirir ve indirileceği yolu verir.
func (s *Server) loungePagePDF(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	if !s.dashboardOnly(w, r) {
		return
	}
	pageID, _ := strconv.ParseInt(id, 10, 64)
	page, err := s.store.LoungePage(r.Context(), pageID, 0)
	if err != nil {
		fail(w, err)
		return
	}
	html, err := io.ReadAll(http.MaxBytesReader(w, r.Body, pdfMaxHTML))
	if err != nil || len(html) == 0 {
		writeError(w, http.StatusBadRequest, "Sayfa PDF için okunamadı")
		return
	}
	path, err := s.newFilePath(page.Title + ".pdf")
	if err != nil {
		fail(w, err)
		return
	}
	drop := func() { _ = os.RemoveAll(filepath.Dir(path)) }
	if err = pdf.Print(r.Context(), html, path); err != nil {
		drop()
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	time.AfterFunc(pdfKeep, drop)
	writeJSON(w, http.StatusCreated, map[string]any{"path": path})
}

// loungeWaitMax tek bir bekleme isteğinin en uzun süresidir; komut satırı süre dolunca yeniden sorar.
const loungeWaitMax = 5 * time.Minute

// loungeWait GET /api/lounge/wait?session=&replies=1: sohbete yeni bir kullanıcı mesajı ya da cevap kararı gelene dek bekler.
func (s *Server) loungeWait(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), loungeWaitMax)
	defer cancel()
	result, err := s.manager.WaitLounge(ctx, r.URL.Query().Get("session"), r.URL.Query().Get("replies") == "1")
	if errors.Is(err, runtimepkg.ErrLoungeInvalid) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// loungeReplies /api/lounge/replies: kart açma (POST), kartın durumu (GET /{id}), /{id}/draft ve /{id}/result (ajan), /{id}/priority (ajan ve panel), /{id}/decide (yalnız panel).
func (s *Server) loungeReplies(w http.ResponseWriter, r *http.Request, rest []string) {
	if r.Method == http.MethodGet && len(rest) == 1 {
		// Ajan yalnız kartın durumunu görür; içindeki yazışma panelindir.
		id, _ := strconv.ParseInt(rest[0], 10, 64)
		reply, err := s.store.Reply(r.Context(), id)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": reply.ID, "status": reply.Status})
		return
	}
	if r.Method != http.MethodPost {
		method(w)
		return
	}
	if len(rest) == 0 {
		var input struct {
			Channel   string `json:"channel"`
			ChannelID string `json:"channel_id"`
			ThreadTS  string `json:"thread_ts"`
			MessageTS string `json:"message_ts"`
			Person    string `json:"person"`
			Message   string `json:"message"`
			Draft     string `json:"draft"`
			WorkItem  string `json:"work_item"`
			SessionID string `json:"session_id"`
			Priority  string `json:"priority"`
		}
		if !decode(w, r, &input) {
			return
		}
		reply, err := s.manager.AddReply(r.Context(), domain.LoungeReply{Channel: input.Channel, ChannelID: input.ChannelID, ThreadTS: input.ThreadTS, MessageTS: input.MessageTS,
			Person: input.Person, Message: input.Message, Draft: input.Draft, WorkItem: input.WorkItem, SessionID: input.SessionID, Priority: input.Priority})
		respondReply(w, reply, err)
		return
	}
	id, err := strconv.ParseInt(rest[0], 10, 64)
	if err != nil || len(rest) != 2 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var input struct {
		Draft     string `json:"draft"`
		SessionID string `json:"session_id"`
		Action    string `json:"action"`
		Text      string `json:"text"`
		Note      string `json:"note"`
		Error     string `json:"error"`
		Priority  string `json:"priority"`
		// Seen kullanıcının karar verdiği kartın updated_at değeridir.
		Seen time.Time `json:"seen"`
		// Known kullanıcının kartta gördüğü son gönderimin kimliğidir.
		Known int64 `json:"known"`
		// WaitingOnly yalnız karar bekleyen kartı kapatır.
		WaitingOnly bool `json:"waiting_only"`
	}
	switch rest[1] {
	case "draft", "result", "priority", "withdraw":
	case "decide":
		if !s.dashboardOnly(w, r) {
			return
		}
	default:
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if !decode(w, r, &input) {
		return
	}
	var reply domain.LoungeReply
	switch rest[1] {
	case "draft":
		reply, err = s.manager.DraftReply(r.Context(), id, input.Draft, input.SessionID)
	case "priority":
		reply, err = s.manager.PrioritizeReply(r.Context(), id, input.Priority, s.dashboardRequest(r))
	case "result":
		reply, err = s.manager.FinishReply(r.Context(), id, input.Error)
	case "withdraw":
		reply, err = s.manager.WithdrawReply(r.Context(), id, input.Note, input.WaitingOnly)
	case "decide":
		reply, err = s.manager.DecideReply(r.Context(), id, input.Action, input.Text, input.Note, input.Known, input.Seen)
	}
	respondReply(w, reply, err)
}

func respondReply(w http.ResponseWriter, reply domain.LoungeReply, err error) {
	switch {
	case errors.Is(err, runtimepkg.ErrLoungeInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case runtimepkg.IsReplyConflict(err):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		fail(w, err)
	default:
		// Ajan kartın yalnız numarasını ve durumunu öğrenir; içerik panele ve kararı teslim alana gider.
		writeJSON(w, http.StatusOK, map[string]any{"id": reply.ID, "status": reply.Status})
	}
}
