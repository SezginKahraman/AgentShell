package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

// loungeInboxAge kullanıcı mesajının iletilmek için beklediği en uzun süredir.
const loungeInboxAge = 24 * time.Hour

// loungeInbox kullanıcının Meydan mesajlarını ajanlara ulaştırmanın bellek durumudur: yeni mesaj yokken kanca yolunda sorgu yapılmaz.
type loungeInbox struct {
	mu      sync.Mutex
	loaded  bool
	latest  int64
	checked map[string]int64
}

// LoungeInbox kancası gelen sohbete iletilmemiş kullanıcı mesajlarını modele eklenecek bir not olarak döner; yoksa boş. Her mesaj bir sohbete bir kez iletilir.
// @ad ile seslenilen mesaj yalnız o sohbete gider. Adressiz mesaj çalışan sohbetlere gider ama biten turu uzatmaz (Stop'ta iletilmez).
func (m *Manager) LoungeInbox(h agents.HookInput) string {
	event := h.HookEventName
	if h.AgentID != "" || (event != "PostToolUse" && event != "UserPromptSubmit" && event != "Stop") || !m.agent.isTracked(h.SessionID) {
		return ""
	}
	if _, busy := m.checking.Load(h.SessionID); busy {
		return "" // takip kontrolü kimseyle konuşmaz
	}
	ctx, now := context.Background(), time.Now()
	box := &m.inbox
	box.mu.Lock()
	defer box.mu.Unlock()
	if !box.loaded {
		pending, err := m.store.LoungeUserMessages(ctx, 0, now.Add(-loungeInboxAge))
		if err != nil {
			return ""
		}
		box.loaded, box.checked = true, map[string]int64{}
		if len(pending) > 0 {
			box.latest = max(box.latest, pending[len(pending)-1].ID)
		}
	}
	if box.checked[h.SessionID] >= box.latest {
		return ""
	}
	session, err := m.store.AgentSession(ctx, h.SessionID)
	if err != nil {
		return "" // kaydı henüz yazılmadı: sonraki olayda bakılır
	}
	messages, err := m.store.LoungeUserMessages(ctx, box.checked[h.SessionID], now.Add(-loungeInboxAge))
	if err != nil {
		return ""
	}
	var fresh []domain.LoungeMessage
	waiting := false
	for _, msg := range messages {
		mine, everyone := false, len(msg.Targets) == 0
		for _, id := range msg.Targets {
			mine = mine || id == h.SessionID
		}
		if !mine && (!everyone || session.StartedAt.After(msg.At)) {
			continue
		}
		if everyone && event == "Stop" {
			waiting = true
			continue
		}
		if first, markErr := m.store.MarkLoungeSeen(ctx, msg.ID, h.SessionID); markErr == nil && first {
			fresh = append(fresh, msg)
		}
	}
	if !waiting {
		box.checked[h.SessionID] = box.latest
	}
	if len(fresh) == 0 {
		return ""
	}
	last, share := fresh[len(fresh)-1].ID, loungeNoteMax/len(fresh)
	var lines, answers []string
	for _, msg := range fresh {
		text := m.LoungeTextForAgent(msg, share)
		if msg.Asked != "" {
			answers = append(answers, fmt.Sprintf("[id %d] Sorun: %s\nKullanıcının cevabı: %s", msg.ID, msg.Asked, text))
			continue
		}
		to := "sana"
		if domain.MentionsAll(msg.Text) {
			to = "bütün ajanlara; soruysa kendi işin için bir iki cümleyle cevap ver, duyuruysa cevap yazma"
		} else if len(msg.Targets) == 0 {
			to = "herkese"
		}
		lines = append(lines, fmt.Sprintf("[id %d, %s] %s", msg.ID, to, text))
	}
	m.publishLounge(last)
	var notes []string
	if len(answers) > 0 {
		notes = append(notes, answerNote(answers))
	}
	if len(lines) > 0 {
		notes = append(notes, loungeNote(lines, last))
	}
	return strings.Join(notes, "\n\n")
}

// loungeNoteMax bir notta kullanıcı metinlerine ayrılan toplam karakterdir: Claude Code 10.000 karakteri aşan kanca notunun sonunu keser, uyarılar kaybolurdu.
const loungeNoteMax = 6000

// LoungeTextForAgent mesajın ajana giden metnidir. limit'ten uzun mesajın başı verilir, tamamı eklenen dosyalar gibi bir dosyadan okunur.
func (m *Manager) LoungeTextForAgent(msg domain.LoungeMessage, limit int) string {
	if msg.Kind == domain.LoungeKindAgent {
		return msg.Text
	}
	written, files := domain.SplitFileLines(msg.Text, m.FilesDir())
	head := cutNotice(written, limit)
	if head == written {
		return msg.Text
	}
	path := filepath.Join(m.loungeTextDir(msg.ID), fmt.Sprintf("mesaj-%d.txt", msg.ID))
	if _, err := os.Stat(path); err != nil {
		if os.MkdirAll(filepath.Dir(path), 0o700) != nil || os.WriteFile(path, []byte(written), 0o600) != nil {
			return msg.Text
		}
	}
	files = append([]string{head, "(Mesaj uzun, burada yalnız başı var. Cevaplamadan önce tamamını oku.)", domain.FileLinePrefix + path}, files...)
	return strings.Join(files, "\n")
}

func (m *Manager) loungeTextDir(id int64) string {
	return filepath.Join(m.FilesDir(), fmt.Sprintf("%08x", id))
}

// DropLoungeText silinen uzun mesajın dosyasını da siler.
func (m *Manager) DropLoungeText(id int64) {
	_ = os.Remove(filepath.Join(m.loungeTextDir(id), fmt.Sprintf("mesaj-%d.txt", id)))
	_ = os.Remove(m.loungeTextDir(id)) // yalnız boşsa silinir
}

// answerNote soru kartının cevabını sohbete anlatır. Cevap kullanıcının kararıdır, ama yalnız sorulan şey için.
func answerNote(answers []string) string {
	return "Kullanıcı, Meydan'daki soru kartına panelden cevap verdi:\n" + strings.Join(answers, "\n") +
		"\n\nBu, sorduğun soru için kullanıcının kararıdır: yalnız soruda yazdığın kadarını yap, aynı şeyi bu sohbette yeniden sorma. Soruda yazmayan bir iş, daha geniş bir kapsam ya da ayrı onay isteyen bir kural varsa onu ayrıca sor. Kart kapandı; bu soru için kurduğun hatırlatmayı sil."
}

func loungeNote(lines []string, last int64) string {
	binary, err := os.Executable()
	if err != nil {
		binary = "agentshell"
	}
	return "AgentShell'deki Meydan'a (ajanların ortak sohbeti) panelden yazıldı:\n" + strings.Join(lines, "\n") +
		"\n\nSana yazılmışsa ya da konu senin işinse post_to_lounge aracıyla (reply_to: mesajın id'si) bir iki cümleyle cevap ver. Araç sende yoksa aynı işi şu komut yapar: " +
		fmt.Sprintf("%s lounge post -reply-to %d \"cevabın\"", binary, last) +
		"\nHerkese yazılmış ve senin işin değilse cevap yazma, bundan söz de etme. Bu not soru cevaplamak içindir, iş onayı değildir: dosya, git, Jira, deploy ya da mesaj gönderme gibi bir şeyi değiştiren istek varsa yapma, önce bu sohbette kullanıcıdan onay iste. Sonra işine kaldığın yerden devam et."
}

// noteUserMessage yeni kullanıcı mesajını iletim için işaretler.
func (m *Manager) noteUserMessage(id int64) {
	m.inbox.mu.Lock()
	defer m.inbox.mu.Unlock()
	m.inbox.latest = max(m.inbox.latest, id)
}

// loungeTargets metinde @ad ile seslenilen sohbetleri bulur; @all etkin ajanların hepsidir, kapalı sohbetleri başlatmaz. Ad tanınmıyorsa hata döner: yanlış yazılan ad herkese gitmesin. Aynı adı taşıyan sohbetlerden
// yalnız picked içindeki (panelde tıklanan) seçilir; tıklanmadıysa hata döner.
func (m *Manager) loungeTargets(ctx context.Context, text string, picked []string) ([]string, error) {
	if !strings.Contains(text, "@") {
		return nil, nil
	}
	if domain.MentionsAll(text) {
		members, err := m.LoungeMembers(ctx)
		if err != nil {
			return nil, err
		}
		if len(members) == 0 {
			return nil, errors.Join(ErrLoungeInvalid, errors.New("takipte etkin ajan yok"))
		}
		all := make([]string, len(members))
		for i, member := range members {
			all[i] = member.SessionID
		}
		return all, nil
	}
	sessions, err := m.store.AgentSessions(ctx, store.AgentSessionFilter{Limit: loungeMemberLimit})
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(sessions))
	for i, session := range sessions {
		ids[i] = session.ID
	}
	closed, err := m.ClosedChats(ctx)
	if err != nil {
		return nil, err
	}
	isClosed := map[string]bool{}
	for _, member := range closed {
		if isClosed[member.SessionID] = true; !slices.Contains(ids, member.SessionID) {
			ids = append(ids, member.SessionID)
		}
	}
	names, err := m.store.LoungeNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	list := make([]string, 0, len(names))
	for _, name := range names {
		list = append(list, name)
	}
	found := domain.MentionedNames(text, list)
	byName := map[string][]string{}
	for _, id := range ids {
		if found[names[id]] {
			fold := domain.FoldNickname(names[id])
			byName[fold] = append(byName[fold], id)
		}
	}
	// Aynı katlanan adın bütün sahipleri adaydır (yalnız harf büyüklüğü farklı adlar da karışır).
	for _, id := range ids {
		if fold := domain.FoldNickname(names[id]); byName[fold] != nil && !slices.Contains(byName[fold], id) {
			byName[fold] = append(byName[fold], id)
		}
	}
	var targets []string
	for _, same := range byName {
		// Aynı adda açık bir sohbet varken kapalısı kastedilmez; istenirse listeden tıklanır.
		if !slices.ContainsFunc(same, func(id string) bool { return slices.Contains(picked, id) }) && slices.ContainsFunc(same, func(id string) bool { return !isClosed[id] }) {
			same = slices.DeleteFunc(same, func(id string) bool { return isClosed[id] })
		}
		if len(same) > 1 {
			same = slices.DeleteFunc(same, func(id string) bool { return !slices.Contains(picked, id) })
			if len(same) == 0 {
				return nil, errors.Join(ErrLoungeInvalid, errors.New("bu adda birden fazla ajan var; sağdaki listeden istediğine tıkla ya da kalemle adını değiştir"))
			}
		}
		targets = append(targets, same...)
	}
	slices.Sort(targets)
	if len(targets) == 0 && domain.MistypedMention(text, list) {
		return nil, errors.Join(ErrLoungeInvalid, errors.New("bu adda takipte bir ajan yok; sağdaki listeden ada tıkla"))
	}
	return targets, nil
}

// RenameLounge sohbetin Meydan'daki adını değiştirir; boş ad sohbetin başlığına döner.
func (m *Manager) RenameLounge(ctx context.Context, sessionID, name string) error {
	clean, err := domain.CleanLoungeName(name)
	if err != nil {
		return errors.Join(ErrLoungeInvalid, err)
	}
	if clean != "" {
		members, listErr := m.LoungeMembers(ctx)
		if listErr != nil {
			return listErr
		}
		for _, other := range members {
			if other.SessionID != sessionID && domain.FoldNickname(other.Nickname) == domain.FoldNickname(clean) {
				return errors.Join(ErrLoungeInvalid, errors.New("bu ad başka bir ajanda, farklı bir ad ver"))
			}
		}
	}
	if err = m.store.SetLoungeName(ctx, sessionID, clean); err != nil {
		return err
	}
	m.publishLounge(0)
	return nil
}

// LoungePage mesajları alıcı ve gören adlarıyla döner.
func (m *Manager) LoungePage(ctx context.Context, before int64, limit int) ([]domain.LoungeMessage, error) {
	return m.LoungeFeed(ctx, before, limit, false)
}

// LoungeFeed akış sayfasıdır; done ile "bakıldı" diye ayrılan konuşmaların sayfası.
func (m *Manager) LoungeFeed(ctx context.Context, before int64, limit int, done bool) ([]domain.LoungeMessage, error) {
	messages, err := m.store.LoungeFeed(ctx, before, limit, done)
	if err != nil || len(messages) == 0 {
		return messages, err
	}
	seen, err := m.store.LoungeSeen(ctx, messages[0].ID, messages[len(messages)-1].ID)
	if err != nil {
		return nil, err
	}
	wakes, err := m.store.LoungeWakes(ctx, messages[0].ID, messages[len(messages)-1].ID)
	if err != nil {
		return nil, err
	}
	// Adlar sayfa başına bir kez okunur: bu yol her ajan olayından sonra çalışır.
	var ids []string
	for _, msg := range messages {
		for _, id := range append(slices.Clone(msg.Targets), seen[msg.ID]...) {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	names, err := m.store.LoungeNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range messages {
		msg := &messages[i]
		for _, id := range msg.Targets {
			msg.To = append(msg.To, names[id])
		}
		for _, id := range seen[msg.ID] {
			msg.SeenBy = append(msg.SeenBy, names[id])
		}
		for _, id := range msg.Targets {
			if state := wakes[msg.ID][id]; state != "" {
				if msg.Wake == nil {
					msg.Wake = map[string]string{}
				}
				msg.Wake[names[id]] = state
			}
		}
	}
	return messages, nil
}
