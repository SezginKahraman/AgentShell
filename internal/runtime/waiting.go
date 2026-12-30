package runtime

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Kullanıcıdan bir şey bekleyen işin türleri, sırasıyla: ajanı durduranlar, insan bekleyenler, geri kalanı.
const (
	AskPermission = "permission"
	AskWindow     = "window" // yalnız sohbetin kendi penceresinde cevaplanır: Claude'un sorusu, planı
	AskQuestion   = "question"
	AskReply      = "reply"
	AskReminder   = "reminder"
	// Bu ikisi tek iştir ve içinde liste taşır: sayıları öbür bekleyenleri gölgede bırakmasın.
	AskFollowUps = "follow_ups"
	AskReviews   = "reviews"
)

// reviewsStaleAfter hot-review takibinin durduğunu düşündüren süredir (web/src/loungeReviews.tsx STALE_MS); normalde iki dakikada bir yazar.
const reviewsStaleAfter = time.Hour

// UserAsk kullanıcıdan bir şey bekleyen tek bir iştir. Mac uygulamasının çentikteki adası bu listeyi gösterir (mac/island.swift); panel aynı listeyi
// anlık görüntüden kurar (web/src/waiting.ts asksOf).
type UserAsk struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Ref cevabın yazılacağı kaydın kimliğidir.
	Ref       string    `json:"ref,omitempty"`
	Who       string    `json:"who"`
	Text      string    `json:"text"`
	WorkItem  string    `json:"work_item,omitempty"`
	SessionID string    `json:"session_id,omitempty"`
	At        time.Time `json:"at"`
	// Urgent ada kendini gösterir; gerisi yalnız sayıya eklenir.
	Urgent bool `json:"urgent,omitempty"`
	// Place cevabın verileceği uygulamadır (AskWindow ve sohbete cümle isteyen soru); Panel ayrıntının panelde açılacağı yoldur.
	Place string `json:"place,omitempty"`
	Panel string `json:"panel"`
	// Options doluysa soru düğmeyle cevaplanır; boşsa önce Detail okunur.
	Options    []string            `json:"options,omitempty"`
	Detail     *QuestionDetail     `json:"detail,omitempty"`
	Permission *PermissionAsk      `json:"permission,omitempty"`
	Reply      *domain.LoungeReply `json:"reply,omitempty"`
	FollowUps  []domain.FollowUp   `json:"follow_ups,omitempty"`
	Reviews    []domain.Review     `json:"reviews,omitempty"`
}

// QuestionDetail düğmesinden önce okunması gereken sorudur: durdurulan Slack mesajı ya da izin için sohbete yazılacak cümle (Say). Seçenekler burada durur:
// ayrıntıyı göstermeyi bilmeyen eski Mac uygulaması soruyu düğmeyle cevaplatmasın.
type QuestionDetail struct {
	*SendBlock
	Say     string   `json:"say,omitempty"`
	Options []string `json:"options"`
}

// SaveReviews onayını bekleyen MR listesini yeniler.
func (m *Manager) SaveReviews(ctx context.Context, list []domain.Review) error {
	list, err := domain.NormalizeReviews(list)
	if err != nil {
		return err
	}
	before, err := m.store.Reviews(ctx, false)
	if err != nil {
		return err
	}
	if err = m.store.SaveReviews(ctx, list, time.Now()); err != nil {
		return err
	}
	after, err := m.store.Reviews(ctx, false)
	if err == nil {
		m.tidyReviewPosts(ctx, after)
	}
	// Takip iki dakikada bir yazar: değişmeyen liste paneli yenilemez.
	if err == nil && !slices.EqualFunc(before, after, func(a, b domain.Review) bool { a.CheckedAt = b.CheckedAt; return a == b }) {
		m.publishLounge(0)
	}
	return err
}

// SeeReview kullanıcının MR'a baktığını yazar; yeni commit gelene kadar sorulmaz.
func (m *Manager) SeeReview(ctx context.Context, url, sha string) error {
	err := m.store.SeeReview(ctx, url, sha)
	if err == nil {
		if waiting, listErr := m.store.Reviews(ctx, false); listErr == nil {
			m.tidyReviewPosts(ctx, waiting)
		}
		m.publishLounge(0)
	}
	return err
}

// tidyReviewPosts MR nöbetçisinin işi biten mesajlarını akıştan alır: kullanıcının baktığı, onaylanan, birleşen ya da yeniden incelenen MR'ın eski mesajı.
func (m *Manager) tidyReviewPosts(ctx context.Context, waiting []domain.Review) {
	posts, err := m.store.ReviewPosts(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "uyarı: MR mesajları okunamadı: %v\n", err)
		return
	}
	current := map[string]bool{}
	for _, review := range waiting {
		current[review.Ref] = true
	}
	moved := false
	for _, post := range posts { // yeniden eskiye: aynı MR'ın yalnız son mesajı kalır
		title, _, _ := strings.Cut(strings.TrimPrefix(post.Text, domain.ReviewPostPrefix), "\n")
		ref := strings.ReplaceAll(title, " ", "")
		if current[ref] {
			current[ref] = false
			continue
		}
		if err = m.store.SetLoungeDone(ctx, post.ID, time.Now(), domain.LoungeSystemName); err != nil {
			fmt.Fprintf(os.Stderr, "uyarı: MR mesajı ayrılamadı: %v\n", err)
			continue
		}
		moved = true
	}
	if moved {
		m.publishLounge(0)
	}
}

// UserAsks kullanıcının sırasını bekleyen her şeydir, gösterileceği sırayla.
func (m *Manager) UserAsks(ctx context.Context) ([]UserAsk, error) {
	members, err := m.loungeMembers(ctx, true)
	if err != nil {
		return nil, err
	}
	out := []UserAsk{}
	for _, member := range members {
		ask := UserAsk{ID: "window-" + member.SessionID, Kind: AskWindow, Who: member.Nickname, WorkItem: member.WorkItem, SessionID: member.SessionID, At: member.StateSince, Urgent: true, Panel: "/lounge"}
		if member.Approval != nil {
			for i := range member.Approval.Requests {
				request := &member.Approval.Requests[i]
				one := ask
				one.ID, one.Ref, one.Kind, one.Permission, one.Text = request.ID, request.ID, AskPermission, request, request.Note
				out = append(out, one)
			}
			if len(member.Approval.Requests) > 0 {
				continue
			}
			ask.Place, ask.Text = member.Approval.Place, windowText(member.Approval.ToolUse)
		}
		out = append(out, ask)
	}
	slices.SortStableFunc(out, func(a, b UserAsk) int { return a.At.Compare(b.At) })

	questions, err := m.store.OpenQuestions(ctx)
	if err != nil {
		return nil, err
	}
	var blocks map[int64]SendBlock
	if len(questions) > 0 {
		if blocks, err = m.SendBlocks(ctx); err != nil {
			return nil, err
		}
	}
	for _, q := range questions {
		ask := UserAsk{ID: fmt.Sprintf("question-%d", q.ID), Ref: fmt.Sprint(q.ID), Kind: AskQuestion, Who: q.Nickname, Text: q.Text, WorkItem: q.WorkItem, SessionID: q.SessionID, At: q.At, Urgent: true, Panel: fmt.Sprintf("/lounge?message=%d", q.ID)}
		if block, blocked := blocks[q.ID]; !blocked && q.Question.SayInChat == "" {
			ask.Options = q.Question.Options
		} else {
			ask.Detail = &QuestionDetail{Say: q.Question.SayInChat, Options: q.Question.Options}
			if blocked {
				ask.Detail.SendBlock = &block
			}
			if q.Question.SayInChat != "" {
				if session, sessionErr := m.store.AgentSession(ctx, q.SessionID); sessionErr == nil {
					ask.Place = m.ChatApps(ctx)(session)
				}
			}
		}
		out = append(out, ask)
	}

	now := time.Now()
	replies, err := m.Replies(ctx)
	if err != nil {
		return nil, err
	}
	replies = slices.DeleteFunc(replies, func(r domain.LoungeReply) bool { return !replyNeedsUser(r, now) })
	rank := map[string]int{domain.PriorityHigh: -1, domain.PriorityLow: 1}
	slices.SortStableFunc(replies, func(a, b domain.LoungeReply) int {
		return cmp.Or(rank[a.Priority]-rank[b.Priority], a.CreatedAt.Compare(b.CreatedAt))
	})
	for i := range replies {
		r := &replies[i]
		out = append(out, UserAsk{ID: fmt.Sprintf("reply-%d", r.ID), Ref: fmt.Sprint(r.ID), Kind: AskReply, Who: firstOf(r.Person, "Slack"), Text: r.Message, WorkItem: r.WorkItem, At: r.CreatedAt, Urgent: r.Priority == domain.PriorityHigh, Panel: fmt.Sprintf("/lounge?reply=%d", r.ID), Reply: r})
	}

	reminders, err := m.store.Reminders(ctx) // zaman sırasıyla
	if err != nil {
		return nil, err
	}
	for _, r := range reminders {
		if r.Status == domain.ReminderDue {
			out = append(out, UserAsk{ID: fmt.Sprintf("reminder-%d", r.ID), Ref: fmt.Sprint(r.ID), Kind: AskReminder, Who: "Kendi hatırlatman", Text: r.Text, WorkItem: r.WorkItem, At: r.At, Panel: ReminderURL})
		}
	}
	followUps, err := m.FollowUps(ctx, "")
	if err != nil {
		return nil, err
	}
	followUps = slices.DeleteFunc(followUps, func(f domain.FollowUp) bool { return f.Status != domain.FollowUpNeedsUser })
	if len(followUps) > 0 {
		slices.SortStableFunc(followUps, func(a, b domain.FollowUp) int { return a.NextAt.Compare(b.NextAt) })
		out = append(out, UserAsk{ID: AskFollowUps, Kind: AskFollowUps, Who: "Takip saati", Text: fmt.Sprintf("%d takip sonucu sana kaldı", len(followUps)), At: followUps[0].NextAt, Panel: ReminderURL, FollowUps: followUps})
	}

	reviews, err := m.store.Reviews(ctx, false)
	if err != nil {
		return nil, err
	}
	if len(reviews) > 0 {
		text := fmt.Sprintf("%d MR onayını bekliyor", len(reviews))
		if now.Sub(reviews[0].CheckedAt) > reviewsStaleAfter {
			text += " (liste " + reviews[0].CheckedAt.Local().Format("15:04") + ")"
		}
		out = append(out, UserAsk{ID: AskReviews, Kind: AskReviews, Who: "Review", Text: text, At: reviews[0].At, Panel: "/lounge?reviews=1", Reviews: reviews})
	}
	return out, nil
}

// windowText yalnız sohbetin penceresinde cevaplanan şeyin ne olduğudur.
func windowText(use ToolUse) string {
	switch use.Tool {
	case "AskUserQuestion":
		return "Sana soru sordu"
	case "ExitPlanMode":
		return "Planını onayına sundu"
	case "":
		return "İzin istiyor"
	}
	return firstOf(use.Detail, use.Tool+" için izin istiyor")
}
