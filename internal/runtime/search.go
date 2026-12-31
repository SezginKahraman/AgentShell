package runtime

import (
	"cmp"
	"context"
	"math/bits"
	"slices"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/store"
)

const searchHits = 8

// Search her yerde arar. Sonuçlarda özel yazışma olabilir: yalnız panele verilir, ajanlara açılmaz.
func (m *Manager) Search(ctx context.Context, text string) (domain.SearchResult, error) {
	query := domain.NewSearchQuery(text)
	out := domain.SearchResult{Scanning: m.Scanning()}
	for _, kind := range []string{domain.SearchWorkItem, domain.SearchLounge, domain.SearchPage, domain.SearchChat} {
		group := domain.SearchGroup{Kind: kind, Hits: []domain.SearchHit{}}
		var err error
		switch {
		case len(query.Terms) == 0:
		case kind == domain.SearchChat:
			err = m.searchChats(ctx, query, &group)
		default:
			var docs []store.SearchDoc
			if docs, err = m.store.SearchDocs(ctx, kind); err == nil {
				searchDocs(query, docs, &group)
			}
		}
		if err != nil {
			return out, err
		}
		out.Groups = append(out.Groups, group)
	}
	return out, nil
}

// searchDocs önce başlıkta, sonra tam sözcükle tutanları, eşitlikte yeniyi öne alır.
func searchDocs(query domain.SearchQuery, docs []store.SearchDoc, group *domain.SearchGroup) {
	type ranked struct {
		rank int
		hit  domain.SearchHit
	}
	var found []ranked
	for _, doc := range docs {
		var all domain.SearchMatch
		best, bestText, bestAt := 0, "", 0
		for _, field := range doc.Fields {
			match := query.Match(field)
			all.Found, all.Exact = all.Found|match.Found, all.Exact|match.Exact
			if n := bits.OnesCount(match.Found); n > best {
				best, bestText, bestAt = n, field, match.First
			}
		}
		if !query.All(all) {
			continue
		}
		rank := 0
		if query.All(query.Match(doc.ID + " " + doc.Title)) {
			rank = 2
		}
		if query.AllExact(all) {
			rank++
		}
		found = append(found, ranked{rank, domain.SearchHit{ID: doc.ID, Title: doc.Title, Text: domain.Snippet(bestText, bestAt), At: doc.At, SessionID: doc.SessionID, MessageID: doc.MessageID}})
	}
	slices.SortStableFunc(found, func(a, b ranked) int { return cmp.Or(cmp.Compare(b.rank, a.rank), b.hit.At.Compare(a.hit.At)) })
	group.Total = len(found)
	for _, f := range found[:min(searchHits, len(found))] {
		group.Hits = append(group.Hits, f.hit)
	}
}

// searchChats tam sözcükle tutan sohbetleri yalnız sözcük başı tutanların önüne koyar; her sohbet bir kez görünür.
func (m *Manager) searchChats(ctx context.Context, query domain.SearchQuery, group *domain.SearchGroup) error {
	quoted := `"` + strings.Join(query.Terms, `" "`) + `"`
	exact, err := m.store.SearchChats(ctx, quoted)
	if err != nil {
		return err
	}
	prefix, err := m.store.SearchChats(ctx, `"`+strings.Join(query.Terms, `"* "`)+`"*`)
	if err != nil {
		return err
	}
	group.Total = len(prefix)
	seen := map[string]bool{}
	for _, match := range append(exact, prefix...) {
		if len(group.Hits) == searchHits {
			break
		}
		if seen[match.Session] {
			continue
		}
		seen[match.Session] = true
		// Betiğin açtığı ve panelin tanımadığı oturum açılamaz (PastChats de atlar).
		if _, err := m.store.AgentSession(ctx, match.Session); err != nil && strings.HasPrefix(agents.ReadEntrypoint(match.Path), "sdk") {
			group.Total--
			continue
		}
		text := agents.ReadLineText(match.Path, match.Offset)
		if text == "" {
			continue // dosya bu arada değişti
		}
		group.Hits = append(group.Hits, domain.SearchHit{ID: match.Session, Title: m.chatTitle(ctx, match.Session), Text: domain.Snippet(text, max(0, query.Match(text).First)),
			At: time.Unix(match.At, 0).UTC(), SessionID: match.Session})
	}
	return nil
}
