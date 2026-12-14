package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Ekip kayıt defterleri (git): kullanıcının panelden eklediği kaynaklar. Kimlik bilgisi saklanmaz.

const teamCols = `id,name,url,ref,auth,auto_approve,status,error,last_fetch_at,last_attempt_at,package_count,created_at`

func scanTeam(row scanner) (domain.TeamRegistry, error) {
	var v domain.TeamRegistry
	var auto int
	var fetched, attempted, created string
	err := row.Scan(&v.ID, &v.Name, &v.URL, &v.Ref, &v.Auth, &auto, &v.Status, &v.Error, &fetched, &attempted, &v.PackageCount, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	v.AutoApprove = auto != 0
	v.LastFetchAt = parseTimePtr(sql.NullString{String: fetched, Valid: fetched != ""})
	v.LastAttemptAt = parseTimePtr(sql.NullString{String: attempted, Valid: attempted != ""})
	v.CreatedAt = parseTime(created)
	return v, nil
}

// TeamRegistries ekip kayıt defterlerini ekleme sırasıyla döner.
func (s *Store) TeamRegistries(ctx context.Context) ([]domain.TeamRegistry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+teamCols+` FROM team_registries ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.TeamRegistry
	for rows.Next() {
		v, scanErr := scanTeam(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// TeamRegistry bir kayıt defterini okur; yoksa ErrNotFound.
func (s *Store) TeamRegistry(ctx context.Context, id string) (domain.TeamRegistry, error) {
	return scanTeam(s.db.QueryRowContext(ctx, `SELECT `+teamCols+` FROM team_registries WHERE id=?`, id))
}

// SaveTeamRegistry kayıt defterini yazar (ekler ya da günceller). URL ve ref sonradan değişmez. Güncellemede auto_approve'a DOKUNULMAZ: o ayar yalnız SetTeamRegistryAutoApprove ile (tek sütunluk
// UPDATE) değişir; böylece eski bir kaydı geri yazan bir çağrı kullanıcının kararını ezemez.
func (s *Store) SaveTeamRegistry(ctx context.Context, v *domain.TeamRegistry) error {
	if v.CreatedAt.IsZero() {
		v.CreatedAt = time.Now().UTC()
	}
	fetched, attempted := "", ""
	if v.LastFetchAt != nil {
		fetched = ts(*v.LastFetchAt)
	}
	if v.LastAttemptAt != nil {
		attempted = ts(*v.LastAttemptAt)
	}
	auto := 0
	if v.AutoApprove {
		auto = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO team_registries(`+teamCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET name=excluded.name,status=excluded.status,error=excluded.error,last_fetch_at=excluded.last_fetch_at,last_attempt_at=excluded.last_attempt_at,package_count=excluded.package_count`,
		v.ID, v.Name, v.URL, v.Ref, v.Auth, auto, v.Status, v.Error, fetched, attempted, v.PackageCount, ts(v.CreatedAt))
	return err
}

// UpdateTeamRegistryFetch bir çekmenin sonucunu yazar: YALNIZ çekme sütunları (ad, durum, hata, son çekme, son deneme, paket sayısı). auto_approve ve adres alanlarına dokunmaz; güncel kaydı döner.
func (s *Store) UpdateTeamRegistryFetch(ctx context.Context, v domain.TeamRegistry) (domain.TeamRegistry, error) {
	fetched, attempted := "", ""
	if v.LastFetchAt != nil {
		fetched = ts(*v.LastFetchAt)
	}
	if v.LastAttemptAt != nil {
		attempted = ts(*v.LastAttemptAt)
	}
	result, err := s.db.ExecContext(ctx, `UPDATE team_registries SET name=?,status=?,error=?,last_fetch_at=?,last_attempt_at=?,package_count=? WHERE id=?`,
		v.Name, v.Status, v.Error, fetched, attempted, v.PackageCount, v.ID)
	if err != nil {
		return v, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return v, ErrNotFound // çekme sürerken kayıt defteri kaldırıldı
	}
	return s.TeamRegistry(ctx, v.ID)
}

// SetTeamRegistryAutoApprove kendiliğinden onay ayarını tek sütunluk UPDATE ile değiştirir ve güncel kaydı döner.
func (s *Store) SetTeamRegistryAutoApprove(ctx context.Context, id string, on bool) (domain.TeamRegistry, error) {
	value := 0
	if on {
		value = 1
	}
	result, err := s.db.ExecContext(ctx, `UPDATE team_registries SET auto_approve=? WHERE id=?`, value, id)
	if err != nil {
		return domain.TeamRegistry{}, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return domain.TeamRegistry{}, ErrNotFound
	}
	return s.TeamRegistry(ctx, id)
}

// DeleteTeamRegistry kaydı siler (kurulu örnekler etkilenmez).
func (s *Store) DeleteTeamRegistry(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM team_registries WHERE id=?`, id)
	return err
}
