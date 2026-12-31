package store

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// ChatMatch bir sohbetin eşleşen en yeni satırıdır.
type ChatMatch struct {
	Session, Path string
	At, Offset    int64
}

// SearchChats FTS sorgusuna uyan sohbetleri, sohbet başına bir satır olarak yeniden eskiye döner.
func (s *Store) SearchChats(ctx context.Context, match string) ([]ChatMatch, error) {
	// SQLite'ta MAX ile birlikte seçilen sütunlar en büyük değeri taşıyan satırdan gelir.
	rows, err := s.db.QueryContext(ctx, `SELECT t.session,t.path,MAX(l.at),l."offset" FROM chat_fts JOIN chat_lines l ON l.id=chat_fts.rowid JOIN transcript_files t ON t.id=l.file
WHERE chat_fts MATCH ? GROUP BY t.session ORDER BY 3 DESC`, match)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChatMatch
	for rows.Next() {
		var m ChatMatch
		if err = rows.Scan(&m.Session, &m.Path, &m.At, &m.Offset); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SearchDoc transkript dışındaki aranabilir bir kayıttır. Fields parça seçme sırasıyla aranacak metinlerdir.
type SearchDoc struct {
	ID, Title, SessionID string
	MessageID            int64
	At                   time.Time
	Fields               []string
}

func (s *Store) eachRow(ctx context.Context, query string, scan func(row scanner) error) error {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err = scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// SearchDocs gruba giren kayıtların hepsidir: madde, Meydan mesajı ve sayfa sayısı küçüktür, bellekte aranır.
func (s *Store) SearchDocs(ctx context.Context, kind string) ([]SearchDoc, error) {
	var out []SearchDoc
	var err error
	switch kind {
	case domain.SearchWorkItem:
		at := map[string]int{}
		err = s.eachRow(ctx, `SELECT key,title,status,status_note,next_step,updated_at FROM work_items`, func(row scanner) error {
			var key, title, status, note, next, updated string
			if err := row.Scan(&key, &title, &status, &note, &next, &updated); err != nil {
				return err
			}
			at[key] = len(out)
			out = append(out, SearchDoc{ID: key, Title: title, At: parseTime(updated), Fields: []string{note, next, status, key, title}})
			return nil
		})
		if err != nil {
			return nil, err
		}
		err = s.eachRow(ctx, `SELECT key,at,changes,summary FROM work_item_updates ORDER BY id DESC`, func(row scanner) error {
			var key, updated, changes, summary string
			if err := row.Scan(&key, &updated, &changes, &summary); err != nil {
				return err
			}
			i, ok := at[key]
			if !ok {
				return nil
			}
			out[i].Fields = append(out[i].Fields, summary)
			var fields []domain.WorkItemFieldChange
			_ = json.Unmarshal([]byte(changes), &fields)
			for _, field := range fields {
				out[i].Fields = append(out[i].Fields, field.After)
			}
			if when := parseTime(updated); when.After(out[i].At) {
				out[i].At = when
			}
			return nil
		})
	case domain.SearchLounge:
		err = s.eachRow(ctx, `SELECT m.id,m.at,m.session_id,m.nickname,m.text,`+loungeName+loungeFrom, func(row scanner) error {
			var doc SearchDoc
			var at, nickname, text, given, title, nick string
			if err := row.Scan(&doc.MessageID, &at, &doc.SessionID, &nickname, &text, &given, &title, &nick); err != nil {
				return err
			}
			if doc.Title = loungeDisplayName(given, title, nick); doc.Title == "" {
				doc.Title = nickname
			}
			doc.ID, doc.At, doc.Fields = strconv.FormatInt(doc.MessageID, 10), parseTime(at), []string{text}
			out = append(out, doc)
			return nil
		})
	case domain.SearchPage:
		err = s.eachRow(ctx, `SELECT p.id,p.title,v.at,v.session_id,v.content FROM lounge_pages p JOIN lounge_page_versions v ON v.page_id=p.id AND v.version=p.version`, func(row scanner) error {
			var doc SearchDoc
			var at, content string
			if err := row.Scan(&doc.ID, &doc.Title, &at, &doc.SessionID, &content); err != nil {
				return err
			}
			doc.At, doc.Fields = parseTime(at), []string{content, doc.Title}
			out = append(out, doc)
			return nil
		})
	}
	return out, err
}
