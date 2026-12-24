package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// ErrPageChanged sayfa, yazanın okuduğu sürümden sonra değişmiştir.
var ErrPageChanged = errors.New("sayfa bu arada değişti: read_lounge_page ile son sürümü oku, değişikliğini onun üzerine yaz")

// SaveLoungePage yeni sayfa açar ya da var olanın in.Version sürümü üzerine yeni sürüm yazar; sayfanın kimliğini ve yeni sürümünü döner.
func (s *Store) SaveLoungePage(ctx context.Context, in domain.LoungePageInput, workItem, nickname string, at time.Time) (id int64, version int, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	diagrams, preview := domain.PageDiagrams(in.Content)
	id, version = in.ID, in.Version+1
	if in.ID == 0 {
		result, insertErr := tx.ExecContext(ctx, `INSERT INTO lounge_pages(title,work_item,version,diagrams,preview,created_at) VALUES(?,?,1,?,?,?)`, in.Title, workItem, diagrams, preview, agentTS(at))
		if insertErr != nil {
			return 0, 0, insertErr
		}
		if id, err = result.LastInsertId(); err != nil {
			return 0, 0, err
		}
	} else {
		err = affected(tx.ExecContext(ctx, `UPDATE lounge_pages SET title=COALESCE(NULLIF(?,''),title), work_item=CASE WHEN work_item='' THEN ? ELSE work_item END, version=?, diagrams=?, preview=? WHERE id=? AND version=?`,
			in.Title, workItem, version, diagrams, preview, in.ID, in.Version))
		if errors.Is(err, ErrNotFound) {
			var found int
			if scanErr := tx.QueryRowContext(ctx, `SELECT 1 FROM lounge_pages WHERE id=?`, in.ID).Scan(&found); scanErr == nil {
				return 0, 0, ErrPageChanged
			}
		}
		if err != nil {
			return 0, 0, err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO lounge_page_versions(page_id,version,at,nickname,content) VALUES(?,?,?,?,?)`, id, version, agentTS(at), nickname, in.Content); err != nil {
		return 0, 0, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM lounge_page_versions WHERE page_id=? AND version<=?`, id, version-domain.LoungePageKeep); err != nil {
		return 0, 0, err
	}
	return id, version, tx.Commit()
}

const (
	pageCols = `p.id,p.title,p.work_item,p.version,p.diagrams,p.created_at,v.version,v.at,v.session_id,v.nickname,` + loungeName
	pageFrom = ` FROM lounge_pages p JOIN lounge_page_versions v ON v.page_id=p.id LEFT JOIN lounge_names u ON u.session_id=v.session_id LEFT JOIN agent_sessions s ON s.id=v.session_id LEFT JOIN lounge_nicks n ON n.session_id=v.session_id`
)

func scanPage(row scanner, extra ...any) (domain.LoungePage, error) {
	var p domain.LoungePage
	var created, at, nickname, given, title, nick string
	err := row.Scan(append([]any{&p.ID, &p.Title, &p.WorkItem, &p.Latest, &p.Diagrams, &created, &p.Version, &at, &p.SessionID, &nickname, &given, &title, &nick}, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	p.CreatedAt, p.At = parseTime(created), parseTime(at)
	if p.Author = loungeDisplayName(given, title, nick); p.Author == "" {
		p.Author = nickname
	}
	return p, err
}

// LoungePage sayfayı içeriği ve saklanan sürümleriyle döner; version sıfırsa son sürüm. Sayfa ya da sürüm yoksa ErrNotFound.
func (s *Store) LoungePage(ctx context.Context, id int64, version int) (domain.LoungePage, error) {
	var content string
	page, err := scanPage(s.db.QueryRowContext(ctx, `SELECT `+pageCols+`,v.content`+pageFrom+` WHERE p.id=? AND v.version=CASE WHEN ?=0 THEN p.version ELSE ? END`, id, version, version), &content)
	if err != nil {
		return page, err
	}
	page.Content = content
	page.Diagrams, _ = domain.PageDiagrams(content)
	all, err := s.queryPages(ctx, ` WHERE p.id=? ORDER BY v.version DESC`, id)
	for _, item := range all {
		page.Versions = append(page.Versions, domain.LoungePageVersion{Version: item.Version, At: item.At, Author: item.Author})
	}
	return page, err
}

// LoungePages sayfaları içeriksiz, son yazılan önce döner; workItem doluysa yalnız o maddeninkiler.
func (s *Store) LoungePages(ctx context.Context, workItem string) ([]domain.LoungePage, error) {
	return s.queryPages(ctx, ` WHERE v.version=p.version AND (?='' OR p.work_item=?) ORDER BY v.at DESC, p.id DESC LIMIT 200`, workItem, workItem)
}

func (s *Store) queryPages(ctx context.Context, where string, args ...any) ([]domain.LoungePage, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+pageCols+pageFrom+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.LoungePage{}
	for rows.Next() {
		page, scanErr := scanPage(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, page)
	}
	return out, rows.Err()
}

func (s *Store) LoungePageCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM lounge_pages`).Scan(&n)
	return n, err
}

// DeleteLoungePage sayfayı bütün sürümleriyle siler; mesajları kalır, kartları kaybolur.
func (s *Store) DeleteLoungePage(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = affected(tx.ExecContext(ctx, `DELETE FROM lounge_pages WHERE id=?`, id)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM lounge_page_versions WHERE page_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
