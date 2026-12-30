package store

import (
	"context"
	"slices"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// reviewMemory listeden düşen MR'ın "Baktım" işaretinin hatırlandığı süredir: taslağa çekilip geri açılan MR aynı commit için yeniden sorulmasın.
const reviewMemory = 30 * 24 * time.Hour

// SaveReviews onay bekleyen MR'ların tam listesini yazar: listede olmayan görünmez olur, kullanıcının "Baktım" dediği commit hatırlanır.
func (s *Store) SaveReviews(ctx context.Context, list []domain.Review, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE reviews SET listed=0`); err != nil {
		return err
	}
	for _, r := range list {
		if _, err = tx.ExecContext(ctx, `INSERT INTO reviews(url,ref,title,author,sha,score,note,approvals,conflict,ready,at,checked_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(url) DO UPDATE SET ref=excluded.ref, title=excluded.title, author=excluded.author, score=excluded.score, note=excluded.note, approvals=excluded.approvals,
 conflict=excluded.conflict, ready=excluded.ready, checked_at=excluded.checked_at, listed=1, at=CASE WHEN sha=excluded.sha THEN at ELSE excluded.at END, sha=excluded.sha`,
			r.URL, r.Ref, r.Title, r.Author, r.SHA, r.Score, r.Note, r.Approvals, r.Conflict, r.Ready && !r.Conflict, agentTS(now), agentTS(now)); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM reviews WHERE listed=0 AND (seen_sha='' OR checked_at<?)`, agentTS(now.Add(-reviewMemory))); err != nil {
		return err
	}
	return tx.Commit()
}

// Reviews onay bekleyen MR'lardan seen değilse kullanıcının henüz bakmadıkları, seen ise "Baktım" dedikleridir: önce onaylanabilir olanlar, sonra tek onayı
// eksik olanlar, çakışması olanlar sonda, sonra en uzun bekleyen.
func (s *Store) Reviews(ctx context.Context, seen bool) ([]domain.Review, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT url,ref,title,author,sha,score,note,approvals,conflict,at,checked_at,ready FROM reviews WHERE listed=1 AND (seen_sha=sha)=? ORDER BY conflict, ready DESC, approvals DESC, at, ref`, seen)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Review{}
	for rows.Next() {
		var r domain.Review
		var at, checked string
		if err = rows.Scan(&r.URL, &r.Ref, &r.Title, &r.Author, &r.SHA, &r.Score, &r.Note, &r.Approvals, &r.Conflict, &at, &checked, &r.Ready); err != nil {
			return nil, err
		}
		r.At, r.CheckedAt = parseTime(at), parseTime(checked)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SeeReview kullanıcının sha'ya baktığını yazar. Bu arada yeni commit geldiyse ya da MR listeden düştüyse ErrNotFound döner.
func (s *Store) SeeReview(ctx context.Context, url, sha string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE reviews SET seen_sha=sha WHERE url=? AND sha=? AND listed=1`, url, sha)
	if err != nil {
		return err
	}
	if n, countErr := result.RowsAffected(); countErr != nil || n == 0 {
		return ErrNotFound
	}
	return nil
}

// ReviewPosts nöbetçilerin akışta duran MR inceleme mesajlarıdır, yeniden eskiye. Yanıt yazılmış ya da kullanıcının akışa geri aldığı (done_by dolu) mesaj yoktur: onlar
// kendiliğinden ayrılmaz.
func (s *Store) ReviewPosts(ctx context.Context) ([]domain.LoungeMessage, error) {
	list, err := s.loungeMessages(ctx, `WHERE m.done_at='' AND m.done_by='' AND m.kind=? AND m.session_id LIKE ? AND m.text LIKE ? AND NOT EXISTS(SELECT 1 FROM lounge_messages c WHERE c.reply_to=m.id) ORDER BY m.id DESC`, domain.LoungeKindAgent, domain.WatcherSession("%"), domain.ReviewPostPrefix+"%")
	slices.Reverse(list)
	return list, err
}
