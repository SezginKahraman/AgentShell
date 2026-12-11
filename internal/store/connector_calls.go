package store

import (
	"context"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// Bağlayıcı çağrı kayıtları (M2.3). Bağlayıcı başına en yeni 1000 satır tutulur; eklemede budanır.

// ConnectorCallRetention bağlayıcı başına saklanan en çok çağrı kaydıdır.
const ConnectorCallRetention = 1000

const callCols = `id,at,alias,connector_id,instance_id,tool,real_tool,caller,duration_ms,status,is_error,result_bytes,args`

// AddConnectorCall bir çağrıyı kaydeder (kimliğini doldurur) ve aynı bağlayıcının eski satırlarını budar.
func (s *Store) AddConnectorCall(ctx context.Context, c *domain.ConnectorCall) error {
	if c.At.IsZero() {
		c.At = time.Now().UTC()
	}
	isError := 0
	if c.IsError {
		isError = 1
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO connector_calls(at,alias,connector_id,instance_id,tool,real_tool,caller,duration_ms,status,is_error,result_bytes,args) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		ts(c.At), c.Alias, c.ConnectorID, c.InstanceID, c.Tool, c.RealTool, c.Caller, c.DurationMS, c.Status, isError, c.ResultBytes, c.Args)
	if err != nil {
		return err
	}
	c.ID, _ = result.LastInsertId()
	_, err = s.db.ExecContext(ctx, `DELETE FROM connector_calls WHERE connector_id=? AND id <= (SELECT id FROM connector_calls WHERE connector_id=? ORDER BY id DESC LIMIT 1 OFFSET ?)`, c.ConnectorID, c.ConnectorID, ConnectorCallRetention)
	return err
}

// ConnectorCalls bir bağlayıcının (kayıt kimliğiyle) çağrılarını en yeniden eskiye verir; before doluysa yalnız o kimlikten küçükler (imleç).
func (s *Store) ConnectorCalls(ctx context.Context, connectorID string, limit int, before int64) ([]domain.ConnectorCall, error) {
	query := `SELECT ` + callCols + ` FROM connector_calls WHERE connector_id=?`
	args := []any{connectorID}
	if before > 0 {
		query += ` AND id<?`
		args = append(args, before)
	}
	query += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.ConnectorCall
	for rows.Next() {
		var c domain.ConnectorCall
		var at string
		var isError int
		if err = rows.Scan(&c.ID, &at, &c.Alias, &c.ConnectorID, &c.InstanceID, &c.Tool, &c.RealTool, &c.Caller, &c.DurationMS, &c.Status, &isError, &c.ResultBytes, &c.Args); err != nil {
			return nil, err
		}
		c.At, c.IsError = parseTime(at), isError != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// ConnectorWriteApproval bağlayıcının kayıtlı yazma onayı ayarını verir (ayar yoksa ok false: varsayılan geçerli).
func (s *Store) ConnectorWriteApproval(ctx context.Context, connectorID string) (enabled, ok bool, err error) {
	var value int
	row := s.db.QueryRowContext(ctx, `SELECT write_approval FROM connector_settings WHERE connector_id=?`, connectorID)
	if scanErr := row.Scan(&value); scanErr != nil {
		return false, false, nil
	}
	return value != 0, true, nil
}

// SetConnectorWriteApproval ayarı yazar.
func (s *Store) SetConnectorWriteApproval(ctx context.Context, connectorID string, enabled bool) error {
	value := 0
	if enabled {
		value = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO connector_settings(connector_id,write_approval) VALUES(?,?) ON CONFLICT(connector_id) DO UPDATE SET write_approval=excluded.write_approval`, connectorID, value)
	return err
}
