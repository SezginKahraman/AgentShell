package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// TranscriptFile taranan bir konuşma dosyasıdır. Last son sayılan API yanıtıdır (tarayıcının JSON'u).
type TranscriptFile struct {
	Path, Session, Last string
	Offset, Size        int64
}

// UsageRow usage_hours satırıdır. Hour saat başının unix saniyesidir. Sohbette Step yardımcı ajan dosyasını ayırır.
type UsageRow struct {
	Hour                                   int64
	Source, SourceID, Step, Model, Account string
	Calls                                  int
	Input, CacheWrite, CacheRead, Output   int64
	Cost                                   float64
}

// ChatDoc aranabilir bir sohbet satırıdır; metin saklanmaz, yalnız dizine girer.
type ChatDoc struct {
	Offset, At int64
	Text       string
}

// contentless FTS5 metni tutmaz; parça konuşma dosyasından okunur. detail=none dizini küçültür: AND ve sözcük başı araması yeter.
const usageSchema = `
CREATE TABLE IF NOT EXISTS transcript_files (id INTEGER PRIMARY KEY, path TEXT NOT NULL UNIQUE, session TEXT NOT NULL, "offset" INTEGER NOT NULL, size INTEGER NOT NULL, at TEXT NOT NULL, last TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS transcript_files_session ON transcript_files(session);
CREATE TABLE IF NOT EXISTS chat_lines (id INTEGER PRIMARY KEY, file INTEGER NOT NULL, "offset" INTEGER NOT NULL, at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS chat_lines_file ON chat_lines(file);
CREATE VIRTUAL TABLE IF NOT EXISTS chat_fts USING fts5(text, content='', contentless_delete=1, detail=none);
CREATE TABLE IF NOT EXISTS usage_hours (
 hour INTEGER NOT NULL, source TEXT NOT NULL, source_id TEXT NOT NULL, step TEXT NOT NULL, model TEXT NOT NULL, account TEXT NOT NULL,
 calls INTEGER NOT NULL, input INTEGER NOT NULL, cache_write INTEGER NOT NULL, cache_read INTEGER NOT NULL, output INTEGER NOT NULL, cost REAL NOT NULL,
 PRIMARY KEY(hour, source, source_id, step, model, account)
);
CREATE TABLE IF NOT EXISTS usage_limits (account TEXT PRIMARY KEY, data TEXT NOT NULL, at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS usage_reported (session_id TEXT PRIMARY KEY, until INTEGER NOT NULL);
`

func (s *Store) TranscriptFiles(ctx context.Context) (map[string]TranscriptFile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path,session,"offset",size,last FROM transcript_files`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]TranscriptFile{}
	for rows.Next() {
		var f TranscriptFile
		if err = rows.Scan(&f.Path, &f.Session, &f.Offset, &f.Size, &f.Last); err != nil {
			return nil, err
		}
		out[f.Path] = f
	}
	return out, rows.Err()
}

func (s *Store) inTx(ctx context.Context, do func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = do(tx); err != nil {
		return err
	}
	return tx.Commit()
}

const addUsage = `INSERT INTO usage_hours(hour,source,source_id,step,model,account,calls,input,cache_write,cache_read,output,cost) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(hour,source,source_id,step,model,account) DO UPDATE SET calls=calls+excluded.calls, input=input+excluded.input, cache_write=cache_write+excluded.cache_write,
cache_read=cache_read+excluded.cache_read, output=output+excluded.output, cost=cost+excluded.cost`

func insertUsage(ctx context.Context, tx *sql.Tx, rows []UsageRow) error {
	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, addUsage, r.Hour, r.Source, r.SourceID, r.Step, r.Model, r.Account, r.Calls, r.Input, r.CacheWrite, r.CacheRead, r.Output, r.Cost); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) AddUsage(ctx context.Context, rows []UsageRow) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return insertUsage(ctx, tx, rows) })
}

// ApplyScan bir dosyanın okunan parçasını ve yeni konumunu tek işlemde yazar: yarıda kesilirse ne eksik ne çift sayılır.
func (s *Store) ApplyScan(ctx context.Context, f TranscriptFile, usage []UsageRow, docs []ChatDoc) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var id int64
		err := tx.QueryRowContext(ctx, `INSERT INTO transcript_files(path,session,"offset",size,at,last) VALUES(?,?,?,?,?,?)
ON CONFLICT(path) DO UPDATE SET "offset"=excluded."offset", size=excluded.size, at=excluded.at, last=excluded.last RETURNING id`,
			f.Path, f.Session, f.Offset, f.Size, agentTS(time.Now()), f.Last).Scan(&id)
		if err != nil {
			return err
		}
		if err = insertUsage(ctx, tx, usage); err != nil {
			return err
		}
		if len(docs) == 0 {
			return nil
		}
		line, err := tx.PrepareContext(ctx, `INSERT INTO chat_lines(file,"offset",at) VALUES(?,?,?)`)
		if err != nil {
			return err
		}
		defer line.Close()
		index, err := tx.PrepareContext(ctx, `INSERT INTO chat_fts(rowid,text) VALUES(?,?)`)
		if err != nil {
			return err
		}
		defer index.Close()
		for _, doc := range docs {
			result, err := line.ExecContext(ctx, id, doc.Offset, doc.At)
			if err != nil {
				return err
			}
			rowid, err := result.LastInsertId()
			if err != nil {
				return err
			}
			if _, err = index.ExecContext(ctx, rowid, doc.Text); err != nil {
				return err
			}
		}
		return nil
	})
}

func dropChatDocs(ctx context.Context, tx *sql.Tx, path string) error {
	const lines = `SELECT l.id FROM chat_lines l JOIN transcript_files t ON t.id=l.file WHERE t.path=?`
	if _, err := tx.ExecContext(ctx, `DELETE FROM chat_fts WHERE rowid IN (`+lines+`)`, path); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM chat_lines WHERE id IN (`+lines+`)`, path)
	return err
}

// ResetTranscript küçülen dosyanın satırlarını siler; dosya baştan okunur.
func (s *Store) ResetTranscript(ctx context.Context, f TranscriptFile, step string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := dropChatDocs(ctx, tx, f.Path); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM usage_hours WHERE source='chat' AND source_id=? AND step=?`, f.Session, step); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE transcript_files SET "offset"=0, size=0, last='' WHERE path=?`, f.Path)
		return err
	})
}

// DropTranscript silinen dosyanın arama satırlarını siler; kullanımı kalır.
func (s *Store) DropTranscript(ctx context.Context, path string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := dropChatDocs(ctx, tx, path); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM transcript_files WHERE path=?`, path)
		return err
	})
}

// ReportSession sohbetin kullanımını çağıranın kendisinin bildirdiğini not eder: tarayıcı until'e kadarki satırları saymaz (sıfır: sürüyor).
func (s *Store) ReportSession(ctx context.Context, sessionID string, until time.Time) error {
	var at int64
	if !until.IsZero() {
		at = until.Unix() + 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO usage_reported(session_id,until) VALUES(?,?) ON CONFLICT(session_id) DO UPDATE SET until=excluded.until`, sessionID, at)
	return err
}

func (s *Store) ReportedUntil(ctx context.Context, sessionID string) (until int64, reported bool) {
	err := s.db.QueryRowContext(ctx, `SELECT until FROM usage_reported WHERE session_id=?`, sessionID).Scan(&until)
	return until, err == nil
}

func (s *Store) PruneUsage(ctx context.Context, before time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM usage_hours WHERE hour<?`, before.Unix()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM usage_reported WHERE until>0 AND until<?`, before.Unix())
	return err
}

// UsageSince verilen andan bu yana kullanımdır; hesaplar birleştirilir.
func (s *Store) UsageSince(ctx context.Context, since time.Time) ([]UsageRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT hour,source,source_id,step,model,SUM(calls),SUM(cost) FROM usage_hours WHERE hour>=? GROUP BY hour,source,source_id,step,model`, since.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageRow
	for rows.Next() {
		var r UsageRow
		if err = rows.Scan(&r.Hour, &r.Source, &r.SourceID, &r.Step, &r.Model, &r.Calls, &r.Cost); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UsageLimit hesabın son limit kaydıdır.
type UsageLimit struct {
	Account, Data string
	At            time.Time
}

func (s *Store) UsageLimits(ctx context.Context) ([]UsageLimit, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT account,data,at FROM usage_limits ORDER BY account`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageLimit
	for rows.Next() {
		var l UsageLimit
		var at string
		if err = rows.Scan(&l.Account, &l.Data, &at); err != nil {
			return nil, err
		}
		l.At = parseTime(at)
		out = append(out, l)
	}
	return out, rows.Err()
}

// UsageLimit hesabın kaydıdır; yoksa boş kayıt döner.
func (s *Store) UsageLimit(ctx context.Context, account string) (UsageLimit, error) {
	l, at := UsageLimit{Account: account}, ""
	err := s.db.QueryRowContext(ctx, `SELECT data,at FROM usage_limits WHERE account=?`, account).Scan(&l.Data, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return l, nil
	}
	l.At = parseTime(at)
	return l, err
}

func (s *Store) SaveUsageLimit(ctx context.Context, l UsageLimit) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO usage_limits(account,data,at) VALUES(?,?,?) ON CONFLICT(account) DO UPDATE SET data=excluded.data, at=excluded.at`, l.Account, l.Data, agentTS(l.At))
	return err
}

// ChatTitle sohbetin kullanıcının verdiği adı, yoksa başlığıdır; ikisi de yoksa boş ve konuşma dosyasının yolu döner.
func (s *Store) ChatTitle(ctx context.Context, sessionID string) (title, path string) {
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(NULLIF((SELECT name FROM lounge_names WHERE session_id=?1),''), (SELECT title FROM agent_sessions WHERE id=?1), '')`, sessionID).Scan(&title)
	if title == "" {
		_ = s.db.QueryRowContext(ctx, `SELECT path FROM transcript_files WHERE session=?1 AND path LIKE '%/'||?1||'.jsonl' LIMIT 1`, sessionID).Scan(&path)
	}
	return title, path
}
