package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Yazım aracı onayları (M4a): deneme çalıştırması ve deneme kurulumu için kullanıcı onayı. Gizli değer tutulmaz.

const authoringCols = `id,kind,name,version,digest,params_hash,params,summary,secret_names,requested_by,status,created_at,decided_at`

func scanAuthoring(row scanner) (domain.AuthoringApproval, error) {
	var v domain.AuthoringApproval
	var params, summary, secrets, created, decided string
	err := row.Scan(&v.ID, &v.Kind, &v.Name, &v.Version, &v.Digest, &v.ParamsHash, &params, &summary, &secrets, &v.RequestedBy, &v.Status, &created, &decided)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	_ = json.Unmarshal([]byte(params), &v.Params)
	_ = json.Unmarshal([]byte(summary), &v.Summary)
	_ = json.Unmarshal([]byte(secrets), &v.SecretNames)
	v.CreatedAt = parseTime(created)
	v.DecidedAt = parseTimePtr(sql.NullString{String: decided, Valid: decided != ""})
	return v, nil
}

// SaveAuthoringApproval onay kaydını yazar (ekler ya da durumunu günceller).
func (s *Store) SaveAuthoringApproval(ctx context.Context, v *domain.AuthoringApproval) error {
	if v.CreatedAt.IsZero() {
		v.CreatedAt = time.Now().UTC()
	}
	decided := ""
	if v.DecidedAt != nil {
		decided = ts(*v.DecidedAt)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO authoring_approvals(`+authoringCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET status=excluded.status,decided_at=excluded.decided_at`,
		v.ID, v.Kind, v.Name, v.Version, v.Digest, v.ParamsHash, js(nonNilMap(v.Params)), js(nonNilList(v.Summary)), js(nonNilList(v.SecretNames)), v.RequestedBy, v.Status, ts(v.CreatedAt), decided)
	return err
}

// AuthoringApproval bir onay kaydını okur; yoksa ErrNotFound.
func (s *Store) AuthoringApproval(ctx context.Context, id string) (domain.AuthoringApproval, error) {
	return scanAuthoring(s.db.QueryRowContext(ctx, `SELECT `+authoringCols+` FROM authoring_approvals WHERE id=?`, id))
}

// AuthoringApprovals onay kayıtlarını en yeni önce döner; status doluysa yalnız o durumdakiler.
func (s *Store) AuthoringApprovals(ctx context.Context, status string) ([]domain.AuthoringApproval, error) {
	query, args := `SELECT `+authoringCols+` FROM authoring_approvals`, []any{}
	if status != "" {
		query, args = query+` WHERE status=?`, append(args, status)
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY created_at DESC, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AuthoringApproval
	for rows.Next() {
		v, scanErr := scanAuthoring(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// AuthoringApprovalsByDigest bir paket özetine ait onay kayıtlarını döner (bütün tabloyu yüklemeden; özet dizinlidir).
func (s *Store) AuthoringApprovalsByDigest(ctx context.Context, digest string) ([]domain.AuthoringApproval, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+authoringCols+` FROM authoring_approvals WHERE digest=? ORDER BY created_at DESC, id`, digest)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AuthoringApproval
	for rows.Next() {
		v, scanErr := scanAuthoring(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// CountAuthoringApprovals verilen durumdaki onay kaydı sayısını döner.
func (s *Store) CountAuthoringApprovals(ctx context.Context, status string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM authoring_approvals WHERE status=?`, status).Scan(&n)
	return n, err
}

// PruneAuthoringApprovals karara bağlanmış (bekleyen olmayan) ve before'dan önce karar verilmiş (kararı olmayan süresi dolanlar için oluşturulma zamanına bakılır) onay kayıtlarını siler; silinen sayıyı döner.
func (s *Store) PruneAuthoringApprovals(ctx context.Context, before time.Time) (int, error) {
	cutoff := ts(before)
	result, err := s.db.ExecContext(ctx, `DELETE FROM authoring_approvals WHERE status<>'pending' AND (CASE WHEN decided_at<>'' THEN decided_at ELSE created_at END) < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	return int(n), err
}
