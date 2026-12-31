package store

import (
	"context"
	"encoding/json"

	"github.com/agentshell/agentshell/internal/domain"
)

// FlowRecord akışın saklanan hâlidir. Yerleşik akışta Flow betiğin bildirdiği adımları, Saved kullanıcının ayarını taşır.
type FlowRecord struct {
	Flow  domain.Flow       `json:"flow"`
	Saved []domain.FlowStep `json:"saved,omitempty"`
}

// FlowRecords bütün akışlardır, ada göre sıralı.
func (s *Store) FlowRecords(ctx context.Context) ([]FlowRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM flows ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FlowRecord{}
	for rows.Next() {
		var raw string
		var record FlowRecord
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &record); err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, rows.Err()
}

func (s *Store) SaveFlowRecord(ctx context.Context, record FlowRecord) error {
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO flows(name,data) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET data=excluded.data`, record.Flow.Name, string(raw))
	return err
}

func (s *Store) DeleteFlowRecord(ctx context.Context, name string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM flows WHERE name=?`, name)
	return err
}
