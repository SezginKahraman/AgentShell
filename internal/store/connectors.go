package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// MCP bağlayıcı kayıtları (M2). Yapılandırma JSON olarak durur; gizli değer taşımaz (gizli başvurular ${AD} biçiminde kalır).

type connectorConfig struct {
	Transport string                  `json:"transport"`
	Command   string                  `json:"command,omitempty"`
	Args      []string                `json:"args,omitempty"`
	URL       string                  `json:"url,omitempty"`
	Headers   map[string]string       `json:"headers,omitempty"`
	Env       map[string]string       `json:"env,omitempty"`
	Expose    string                  `json:"expose,omitempty"`
	Allow     []string                `json:"allow,omitempty"`
	Writes    []string                `json:"writes,omitempty"`
	Checks    []domain.ConnectorCheck `json:"checks,omitempty"`
	Dir       string                  `json:"dir,omitempty"`
	Test      bool                    `json:"test,omitempty"`
}

const connectorCols = `id,instance_id,capability_id,alias,config,created_at`

func scanConnector(row scanner) (domain.Connector, error) {
	var v domain.Connector
	var config, created string
	err := row.Scan(&v.ID, &v.InstanceID, &v.CapabilityID, &v.Alias, &config, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	if err != nil {
		return v, err
	}
	var c connectorConfig
	_ = json.Unmarshal([]byte(config), &c)
	v.Transport, v.Command, v.Args, v.URL, v.Headers, v.Env, v.Expose, v.Allow, v.Writes, v.Checks, v.Dir, v.Test = c.Transport, c.Command, c.Args, c.URL, c.Headers, c.Env, c.Expose, c.Allow, c.Writes, c.Checks, c.Dir, c.Test
	v.CreatedAt = parseTime(created)
	return v, nil
}

// SaveConnector bağlayıcıyı kimliğe göre yazar (ekler ya da yapılandırmayı günceller). Takma ad benzersizdir.
func (s *Store) SaveConnector(ctx context.Context, v *domain.Connector) error {
	if v.CreatedAt.IsZero() {
		v.CreatedAt = time.Now().UTC()
	}
	config := js(connectorConfig{Transport: v.Transport, Command: v.Command, Args: v.Args, URL: v.URL, Headers: v.Headers, Env: v.Env, Expose: v.Expose, Allow: v.Allow, Writes: v.Writes, Checks: v.Checks, Dir: v.Dir, Test: v.Test})
	_, err := s.db.ExecContext(ctx, `INSERT INTO connectors(`+connectorCols+`) VALUES(?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET config=excluded.config`, v.ID, v.InstanceID, v.CapabilityID, v.Alias, config, ts(v.CreatedAt))
	return err
}

// Connector bir bağlayıcıyı kimliğiyle döner.
func (s *Store) Connector(ctx context.Context, id string) (domain.Connector, error) {
	return scanConnector(s.db.QueryRowContext(ctx, `SELECT `+connectorCols+` FROM connectors WHERE id=?`, id))
}

// Connectors bütün bağlayıcıları oluşturulma sırasıyla döner.
func (s *Store) Connectors(ctx context.Context) ([]domain.Connector, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+connectorCols+` FROM connectors ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Connector
	for rows.Next() {
		v, scanErr := scanConnector(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// DeleteConnector bir bağlayıcı kaydını siler (olmayan kayıt hata değildir).
func (s *Store) DeleteConnector(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM connectors WHERE id=?`, id)
	if err == nil {
		_, err = s.db.ExecContext(ctx, `DELETE FROM connector_settings WHERE connector_id=?`, id)
	}
	if err == nil {
		_, err = s.db.ExecContext(ctx, `DELETE FROM connector_calls WHERE connector_id=?`, id)
	}
	return err
}
