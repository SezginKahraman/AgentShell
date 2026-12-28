package store

import (
	"context"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

// WorkMark bir sohbetin bir anda hangi maddede çalıştığıdır.
type WorkMark struct {
	SessionID, Key string
	At             time.Time
}

// WorkMarks from (dahil) ile to (hariç) arasındaki ajan olaylarını sohbet ve zaman sırasıyla döner.
func (s *Store) WorkMarks(ctx context.Context, from, to time.Time) ([]WorkMark, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT session_id,work_item,at FROM agent_events WHERE at>=? AND at<? ORDER BY session_id,at`, agentTS(from), agentTS(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkMark
	for rows.Next() {
		var mark WorkMark
		var at string
		if err = rows.Scan(&mark.SessionID, &mark.Key, &at); err != nil {
			return nil, err
		}
		mark.At = parseTime(at)
		out = append(out, mark)
	}
	return out, rows.Err()
}

// WorkEvents sohbetin from ile to arasındaki (ikisi de dahil) adı konmuş işleridir: commit, test, deploy gibi. Eskiden yeniye sıralıdır.
func (s *Store) WorkEvents(ctx context.Context, sessionID string, from, to time.Time) ([]domain.AgentEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+agentEventCols+` FROM agent_events WHERE session_id=? AND at>=? AND at<=? AND kind IN ('commit','test_run','mr','pipeline','tag','deploy','jira_transition') ORDER BY at,id`, sessionID, agentTS(from), agentTS(to))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.AgentEvent
	for rows.Next() {
		e, scanErr := scanAgentEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
