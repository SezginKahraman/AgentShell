package runtime

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

func askQuestion(t *testing.T, m *Manager, session, text string, options ...string) int64 {
	t.Helper()
	id, err := m.PostLounge(context.Background(), domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: text, Question: &domain.LoungeQuestion{Options: options}})
	if err != nil {
		t.Fatal(err)
	}
	m.ClaimLoungePost(context.Background(), id, session, true)
	return id
}

func questionManager(t *testing.T) (*Manager, *store.Store, *[]Notice) {
	t.Helper()
	notices := &[]Notice{}
	m, s, _ := agentTestManager(t, Config{Notify: func(n Notice) { *notices = append(*notices, n) }})
	if err := s.SetMacNotifications(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"s1", "s2"} {
		loungeSession(t, s, id, "Sohbet "+id, time.Now().Add(-time.Hour))
		m.agent.markTracked(id)
	}
	return m, s, notices
}

func TestQuestionAnswerGoesOnlyToTheAskingConversation(t *testing.T) {
	m, s, notices := questionManager(t)
	ctx := context.Background()
	id := askQuestion(t, m, "s1", "Base branch master mı?", "Evet", " Evet ", "Hayır")
	open, err := s.OpenQuestions(ctx)
	if err != nil || len(open) != 1 || strings.Join(open[0].Question.Options, "|") != "Evet|Hayır" {
		t.Fatalf("open = %+v, err = %v", open, err)
	}
	if len(*notices) != 1 || !strings.Contains((*notices)[0].Title, "soruyor") {
		t.Fatalf("notices = %+v", *notices)
	}
	if _, err = m.AnswerQuestion(ctx, id, "Evet"); err != nil {
		t.Fatal(err)
	}
	if _, err = m.AnswerQuestion(ctx, id, "Hayır"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("ikinci cevap kabul edildi: %v", err)
	}
	if note := m.LoungeInbox(hook("s2", "PostToolUse")); note != "" {
		t.Fatalf("cevap başka sohbete gitti: %s", note)
	}
	note := m.LoungeInbox(hook("s1", "Stop"))
	if !strings.Contains(note, "Sorun: Base branch master mı?\nKullanıcının cevabı: Evet") || strings.Contains(note, "iş onayı değildir") {
		t.Fatalf("not = %q", note)
	}
	if m.LoungeInbox(hook("s1", "Stop")) != "" {
		t.Fatal("cevap ikinci kez iletildi")
	}
}

// Kapalı sohbet cevabı günler sonra açılınca da almalı; sıradan mesaj bir günde eskir.
func TestQuestionAnswerDoesNotExpire(t *testing.T) {
	m, s, _ := questionManager(t)
	ctx, old := context.Background(), time.Now().Add(-72*time.Hour)
	id := askQuestion(t, m, "s1", "Devam edeyim mi?", "Evet")
	for text, link := range map[string]bool{"Evet": true, "eski mesaj": false} {
		msg := domain.LoungeMessage{At: old, Kind: domain.LoungeKindUser, Text: text, Targets: []string{"s1"}}
		if err := s.AddLoungeMessage(ctx, &msg); err != nil {
			t.Fatal(err)
		}
		if link {
			_, _ = s.MoveQuestion(ctx, id, domain.QuestionOpen, domain.QuestionAnswered, text)
			_ = s.LinkAnswer(ctx, id, msg.ID)
		}
	}
	note := m.LoungeInbox(hook("s1", "UserPromptSubmit"))
	if !strings.Contains(note, "Kullanıcının cevabı: Evet") || strings.Contains(note, "eski mesaj") {
		t.Fatalf("not = %q", note)
	}
}

func TestQuestionIsReplacedOrWithdrawnByItsAuthor(t *testing.T) {
	m, s, _ := questionManager(t)
	ctx := context.Background()
	open := func() (ids []int64) {
		list, _ := s.OpenQuestions(ctx)
		for _, q := range list {
			ids = append(ids, q.ID)
		}
		return ids
	}
	reply := func(session string, to int64) {
		t.Helper()
		id, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "Cevabı aldım.", ReplyTo: to})
		if err != nil {
			t.Fatal(err)
		}
		m.ClaimLoungePost(ctx, id, session, true)
	}
	first := askQuestion(t, m, "s1", "Merge edeyim mi?", "Evet")
	// Bir dakikalık yineleme süzgecinden sonra gelen aynı soru eskisinin yerine geçer.
	second := domain.LoungeMessage{At: time.Now(), Kind: domain.LoungeKindAgent, SessionID: "s1", Text: "Merge edeyim mi?", Question: &domain.LoungeQuestion{Options: []string{"Evet"}}}
	if err := s.AddLoungeMessage(ctx, &second); err != nil {
		t.Fatal(err)
	}
	m.settleQuestion(ctx, second.ID)
	if ids := open(); len(ids) != 1 || ids[0] != second.ID || first == second.ID {
		t.Fatalf("açık sorular = %v", ids)
	}
	reply("s2", second.ID) // başka ajanın yorumu kartı kapatmaz
	if len(open()) != 1 {
		t.Fatal("başka sohbet soruyu kapattı")
	}
	reply("s1", second.ID)
	if ids := open(); len(ids) != 0 {
		t.Fatalf("açık sorular = %v", ids)
	}
	if _, err := m.AnswerQuestion(ctx, second.ID, "Evet"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("kapanan soru cevaplandı: %v", err)
	}
}

func TestQuestionReminderKeepsWorkHours(t *testing.T) {
	m, _, notices := questionManager(t)
	ctx := context.Background()
	askQuestion(t, m, "s1", "Base branch master mı?", "Evet")
	*notices = nil
	asked := time.Now()
	workday := time.Date(asked.Year(), asked.Month(), asked.Day()+1, 10, 0, 0, 0, time.Local)
	for workday.Weekday() == time.Saturday || workday.Weekday() == time.Sunday {
		workday = workday.AddDate(0, 0, 1)
	}
	for _, step := range []struct {
		at   time.Time
		want int
	}{{workday.Add(-3 * time.Hour), 0}, {workday, 1}, {workday.Add(30 * time.Minute), 1}, {workday.Add(61 * time.Minute), 2}, {workday.Add(10 * time.Hour), 2}} {
		m.nudgeQuestions(ctx, step.at)
		if len(*notices) != step.want {
			t.Fatalf("%s: %d bildirim, beklenen %d", step.at.Format("15:04"), len(*notices), step.want)
		}
	}
}

func TestPermissionCardClosesWhenTheUserSaysItInTheChat(t *testing.T) {
	m, s, _ := questionManager(t)
	ctx := context.Background()
	post := func(say string) (int64, error) {
		return m.PostLounge(ctx, domain.LoungeMessage{Kind: domain.LoungeKindAgent, Text: "Stage'e push edeyim mi?", Question: &domain.LoungeQuestion{Options: []string{"Evet", "Bekle"}, SayInChat: say}})
	}
	for _, bad := range []string{"/clear", strings.Repeat("a", 301)} {
		if _, err := post(bad); !errors.Is(err, ErrLoungeInvalid) {
			t.Fatalf("%.10s kabul edildi: %v", bad, err)
		}
	}
	id, err := post("  stage dalına push et\nve v1.2.3-staging tag'ini at ")
	if err != nil {
		t.Fatal(err)
	}
	m.bindLounge(ctx, id, "s1", "", true)
	say := func(session, prompt string) string {
		h := hook(session, "UserPromptSubmit")
		h.Prompt = prompt
		m.NoteSaidInChat(h)
		asked, loadErr := s.LoungeMessage(ctx, id)
		if loadErr != nil {
			t.Fatal(loadErr)
		}
		return asked.Question.Status
	}
	const sentence = "Stage dalına push et ve v1.2.3-staging tag'ini at."
	for _, c := range [][2]string{{"s2", sentence}, {"s1", "bekle, sonra bakalım"}, {"s1", `<cross-session-message from="x">` + sentence + `</cross-session-message>`}} {
		if status := say(c[0], c[1]); status != domain.QuestionOpen {
			t.Fatalf("%v kartı kapattı: %s", c, status)
		}
	}
	if status := say("s1", sentence); status != domain.QuestionAnswered {
		t.Fatalf("kart açık kaldı: %s", status)
	}
	if note := m.LoungeInbox(hook("s1", "Stop")); note != "" {
		t.Fatalf("cümleyi alan sohbete cevap bir daha gitti: %s", note)
	}
}

func TestAnswerKeepsTheAttachedFile(t *testing.T) {
	m, s, _ := questionManager(t)
	id := askQuestion(t, m, "s1", "Hangi görsel?", "İlki")
	file := domain.FileLinePrefix + filepath.Join(m.FilesDir(), "0a1b2c3d", "ekran-goruntusu-2026-12-28.png")
	if _, err := m.AnswerQuestion(context.Background(), id, "bu API_TOKEN=cokgizli1\n"+file); err != nil {
		t.Fatal(err)
	}
	note := m.LoungeInbox(hook("s1", "PostToolUse"))
	if !strings.Contains(note, file) || strings.Contains(note, "cokgizli1") {
		t.Fatalf("not = %q", note)
	}
	if last := lounge(t, s); !strings.HasSuffix(last[len(last)-1].Text, file) {
		t.Fatalf("mesaj = %q", last[len(last)-1].Text)
	}
}

func TestAnswersUserMarksOnlyAnswersToTheUser(t *testing.T) {
	m, s, notices := questionManager(t)
	ctx := context.Background()
	post := func(kind string, replyTo int64, question *domain.LoungeQuestion) int64 {
		t.Helper()
		id, err := m.PostLounge(ctx, domain.LoungeMessage{Kind: kind, Text: "metin", ReplyTo: replyTo, Question: question})
		if err != nil {
			t.Fatal(err)
		}
		if kind == domain.LoungeKindAgent {
			if err = s.BindLoungeMessage(ctx, id, "s1", ""); err != nil {
				t.Fatal(err)
			}
			m.notifyAnswer(ctx, id)
			m.settleQuestion(ctx, id)
		}
		return id
	}
	asked := post(domain.LoungeKindUser, 0, nil)
	info := post(domain.LoungeKindAgent, 0, nil)
	answer := post(domain.LoungeKindAgent, asked, nil)
	post(domain.LoungeKindAgent, info, nil)
	question := post(domain.LoungeKindAgent, asked, &domain.LoungeQuestion{Options: []string{"Evet"}})
	post(domain.LoungeKindUser, answer, nil)
	list, err := s.LoungeMessages(ctx, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range list {
		if msg.AnswersUser != (msg.ID == answer) {
			t.Errorf("mesaj %d: AnswersUser = %v", msg.ID, msg.AnswersUser)
		}
	}
	if ids, idsErr := s.AnswersToUser(ctx, 50); idsErr != nil || len(ids) != 1 || ids[0] != answer {
		t.Errorf("cevaplar = %v, %v", ids, idsErr)
	}
	// Soru kartıyla verilen cevap tek kez, soru olarak bildirilir.
	if len(*notices) != 2 || !strings.HasSuffix((*notices)[0].Title, "cevap verdi") || !strings.HasSuffix((*notices)[1].Title, "soruyor") || !strings.HasSuffix((*notices)[1].URL, fmt.Sprintf("=%d", question)) {
		t.Fatalf("bildirimler = %+v", *notices)
	}
}
