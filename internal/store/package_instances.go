package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Pazar yeri kayıtları: örnekler, kurulum istekleri ve örneğin oluşturduğu nesneler. Gizli parametre değerleri burada tutulmaz (yalnız adları).

const instanceCols = `id,short_id,name,version,source,digest,params,secret_names,status,status_reason,outputs,ports,secret_outputs,files,history,update_error,update_marker,created_at,updated_at,test`

func scanInstance(row scanner) (domain.PackageInstance, error) {
	var v domain.PackageInstance
	var params, secrets, outputs, ports, secretOutputs, files, history, marker, created, updated string
	var test int
	err := row.Scan(&v.ID, &v.ShortID, &v.Name, &v.Version, &v.Source, &v.Digest, &params, &secrets, &v.Status, &v.StatusReason, &outputs, &ports, &secretOutputs, &files, &history, &v.UpdateError, &marker, &created, &updated, &test)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	_ = json.Unmarshal([]byte(params), &v.Params)
	_ = json.Unmarshal([]byte(secrets), &v.SecretNames)
	_ = json.Unmarshal([]byte(outputs), &v.Outputs)
	_ = json.Unmarshal([]byte(ports), &v.Ports)
	_ = json.Unmarshal([]byte(secretOutputs), &v.SecretOutputs)
	_ = json.Unmarshal([]byte(files), &v.Files)
	_ = json.Unmarshal([]byte(history), &v.History)
	if marker != "" {
		var m domain.UpdateMarker
		if json.Unmarshal([]byte(marker), &m) == nil {
			v.UpdateMarker = &m
		}
	}
	v.CreatedAt, v.UpdatedAt = parseTime(created), parseTime(updated)
	v.Test = test != 0
	return v, nil
}

// SavePackageInstance örneği kimliğe göre yazar (ekler ya da günceller).
func (s *Store) SavePackageInstance(ctx context.Context, v *domain.PackageInstance) error {
	now := time.Now().UTC()
	if v.CreatedAt.IsZero() {
		v.CreatedAt = now
	}
	v.UpdatedAt = now
	_, err := s.db.ExecContext(ctx, `INSERT INTO package_instances(`+instanceCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET version=excluded.version,source=excluded.source,digest=excluded.digest,params=excluded.params,secret_names=excluded.secret_names,status=excluded.status,status_reason=excluded.status_reason,outputs=excluded.outputs,ports=excluded.ports,secret_outputs=excluded.secret_outputs,files=excluded.files,history=excluded.history,update_error=excluded.update_error,update_marker=excluded.update_marker,updated_at=excluded.updated_at,test=excluded.test`,
		v.ID, v.ShortID, v.Name, v.Version, v.Source, v.Digest, js(nonNilMap(v.Params)), js(nonNilList(v.SecretNames)), v.Status, v.StatusReason, js(nonNilMap(v.Outputs)), js(nonNilPorts(v.Ports)), js(nonNilList(v.SecretOutputs)), js(nonNilList(v.Files)), js(nonNilEvents(v.History)), v.UpdateError, markerText(v.UpdateMarker), ts(v.CreatedAt), ts(v.UpdatedAt), boolInt(v.Test))
	return err
}

func nonNilMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func nonNilPorts(m map[string]int) map[string]int {
	if m == nil {
		return map[string]int{}
	}
	return m
}

func markerText(m *domain.UpdateMarker) string {
	if m == nil {
		return ""
	}
	data, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(data)
}

func nonNilEvents(l []domain.InstanceEvent) []domain.InstanceEvent {
	if l == nil {
		return []domain.InstanceEvent{}
	}
	return l
}

func nonNilList(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// PackageInstance bir örneği kimliğiyle ya da kısa kimliğiyle okur; yoksa ErrNotFound.
func (s *Store) PackageInstance(ctx context.Context, id string) (domain.PackageInstance, error) {
	return scanInstance(s.db.QueryRowContext(ctx, `SELECT `+instanceCols+` FROM package_instances WHERE id=? OR short_id=?`, id, id))
}

// PackageInstances tüm örnekleri en yeni önce döner.
func (s *Store) PackageInstances(ctx context.Context) ([]domain.PackageInstance, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+instanceCols+` FROM package_instances ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PackageInstance
	for rows.Next() {
		v, scanErr := scanInstance(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// UpdatePackageInstanceStatus yalnız durum ve nedeni günceller (satırın öteki alanlarına dokunmaz) ve yalnız örnek hâlâ varsa ve "installing" değilse yazar; güncellenip güncellenmediğini
// döner. Okuyup bütün satırı yeniden yazmak eşzamanlı parametre güncellemesini ezer ya da kaldırılan örneği geri getirirdi.
func (s *Store) UpdatePackageInstanceStatus(ctx context.Context, id, status, reason string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE package_instances SET status=?, status_reason=?, updated_at=? WHERE id=? AND status<>'installing'`, status, reason, ts(time.Now().UTC()), id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

// DeletePackageInstance örneği ve nesne kayıtlarını siler; yoksa ErrNotFound.
func (s *Store) DeletePackageInstance(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM package_objects WHERE instance_id=?`, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM connector_settings WHERE connector_id IN (SELECT id FROM connectors WHERE instance_id=?)`, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM connector_calls WHERE instance_id=?`, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM connectors WHERE instance_id=?`, id); err != nil {
		return err
	}
	if err = affected(tx.ExecContext(ctx, `DELETE FROM package_instances WHERE id=?`, id)); err != nil {
		return err
	}
	return tx.Commit()
}

const installCols = `id,name,version,source,digest,params,requested_by,status,reason,instance_id,created_at,decided_at,decided_by`

func scanInstall(row scanner) (domain.PackageInstall, error) {
	var v domain.PackageInstall
	var params, created, decided string
	err := row.Scan(&v.ID, &v.Name, &v.Version, &v.Source, &v.Digest, &params, &v.RequestedBy, &v.Status, &v.Reason, &v.InstanceID, &created, &decided, &v.DecidedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	_ = json.Unmarshal([]byte(params), &v.Params)
	v.CreatedAt = parseTime(created)
	v.DecidedAt = parseTimePtr(sql.NullString{String: decided, Valid: decided != ""})
	return v, nil
}

// SavePackageInstall kurulum isteğini yazar (ekler ya da günceller).
func (s *Store) SavePackageInstall(ctx context.Context, v *domain.PackageInstall) error {
	if v.CreatedAt.IsZero() {
		v.CreatedAt = time.Now().UTC()
	}
	decided := ""
	if v.DecidedAt != nil {
		decided = ts(*v.DecidedAt)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO package_installs(`+installCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET status=excluded.status,reason=excluded.reason,instance_id=excluded.instance_id,decided_at=excluded.decided_at,decided_by=excluded.decided_by,digest=excluded.digest`,
		v.ID, v.Name, v.Version, v.Source, v.Digest, js(nonNilMap(v.Params)), v.RequestedBy, v.Status, v.Reason, v.InstanceID, ts(v.CreatedAt), decided, v.DecidedBy)
	return err
}

// PackageInstall bir kurulum isteğini okur; yoksa ErrNotFound.
func (s *Store) PackageInstall(ctx context.Context, id string) (domain.PackageInstall, error) {
	return scanInstall(s.db.QueryRowContext(ctx, `SELECT `+installCols+` FROM package_installs WHERE id=?`, id))
}

// PackageInstalls kurulum isteklerini en yeni önce döner; status doluysa yalnız o durumdakiler.
func (s *Store) PackageInstalls(ctx context.Context, status string) ([]domain.PackageInstall, error) {
	query, args := `SELECT `+installCols+` FROM package_installs`, []any{}
	if status != "" {
		query, args = query+` WHERE status=?`, append(args, status)
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY created_at DESC, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PackageInstall
	for rows.Next() {
		v, scanErr := scanInstall(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// AddPackageObject örneğin oluşturduğu bir nesneyi kaydeder (aynı nesne iki kez yazılmaz).
func (s *Store) AddPackageObject(ctx context.Context, o domain.PackageObject) error {
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO package_objects(instance_id,kind,object_id,position) VALUES(?,?,?,?)`, o.InstanceID, o.Kind, o.ObjectID, o.Position)
	return err
}

// PackageObjects bir örneğin nesnelerini oluşturulma sırasıyla döner.
func (s *Store) PackageObjects(ctx context.Context, instanceID string) ([]domain.PackageObject, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT instance_id,kind,object_id,position FROM package_objects WHERE instance_id=? ORDER BY position, rowid`, instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PackageObject
	for rows.Next() {
		var o domain.PackageObject
		if err = rows.Scan(&o.InstanceID, &o.Kind, &o.ObjectID, &o.Position); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// RemovePackageObject bir nesne kaydını siler (nesnenin kendisi kaldırıldıktan sonra).
func (s *Store) RemovePackageObject(ctx context.Context, instanceID, kind, objectID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM package_objects WHERE instance_id=? AND kind=? AND object_id=?`, instanceID, kind, objectID)
	return err
}

// TestInstanceObjects deneme kurulumlarına (test bayraklı örnekler) ait nesne kimliklerini ve örnek kimliklerini döner: deneme örneğinin launcher, yığın, komut ve bağlayıcıları Komutlar, yığın ve
// bağlayıcı listelerinden bu kümelerle süzülür.
func (s *Store) TestInstanceObjects(ctx context.Context) (objectIDs, instanceIDs map[string]bool, err error) {
	objectIDs, instanceIDs = map[string]bool{}, map[string]bool{}
	rows, err := s.db.QueryContext(ctx, `SELECT o.object_id, i.id FROM package_instances i LEFT JOIN package_objects o ON o.instance_id=i.id WHERE i.test=1`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var object sql.NullString
		var instance string
		if err = rows.Scan(&object, &instance); err != nil {
			return nil, nil, err
		}
		instanceIDs[instance] = true
		if object.Valid {
			objectIDs[object.String] = true
		}
	}
	return objectIDs, instanceIDs, rows.Err()
}
