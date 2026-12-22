package store

import (
	"context"
	"strings"
)

// SetJiraIssueTypes ajanların Jira okumalarından öğrenilen türleri yazar (anahtar -> tür adı). Linkteki her anahtar panoda madde değildir;
// bu yüzden tür work_items'ta değil ayrı tutulur ve öğrenilen anahtar panoya madde açmaz. Boş tür var olanı silmez.
func (s *Store) SetJiraIssueTypes(ctx context.Context, types map[string]string) error {
	for key, issueType := range types {
		if key == "" || issueType == "" {
			continue
		}
		if _, err := s.db.ExecContext(ctx, `INSERT INTO jira_issue_types(key,issue_type) VALUES(?,?)
ON CONFLICT(key) DO UPDATE SET issue_type=excluded.issue_type WHERE issue_type<>excluded.issue_type`, key, issueType); err != nil {
			return err
		}
	}
	return nil
}

// JiraIssueTypes verilen anahtarların bilinen türlerini döner; öğrenilmemişse maddenin kendi kaydındaki tür kullanılır, o da yoksa anahtar yanıtta olmaz.
func (s *Store) JiraIssueTypes(ctx context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	if len(keys) == 0 {
		return out, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(keys)), ",")
	args := make([]any, 0, 2*len(keys))
	for range 2 {
		for _, key := range keys {
			args = append(args, key)
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT key,issue_type FROM work_items WHERE issue_type<>'' AND key IN (`+marks+`)
UNION ALL SELECT key,issue_type FROM jira_issue_types WHERE key IN (`+marks+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, issueType string
		if err := rows.Scan(&key, &issueType); err != nil {
			return nil, err
		}
		out[key] = issueType
	}
	return out, rows.Err()
}
