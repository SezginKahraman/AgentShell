package store

import (
	"context"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
	"github.com/agentshell/agentshell/internal/workitems"
)

// realActivity bir konuşmanın maddede GERÇEKTEN çalıştığını gösteren etkinlikleri seçer: madde kaydını yazan etkinlikler (item_update) ile AgentShell ve Jira araçlarının
// çağrıları (kayıt okuma/yazma, Jira okuma ve geçiş) muhasebedir, çalışma sayılmaz; sprint üyeliği ve ilk görülme bunlara bakmaz.
const realActivity = "kind<>'item_update' AND NOT (substr(tool_name,1,5)='mcp__' AND (instr(tool_name,'agentshell')>0 OR instr(lower(tool_name),'jira')>0))"

// WorkItemFacts bütün maddelerin tarih ve sprint hesabı için gereken geçmişini madde sayısından bağımsız sabit sayıda sorguyla okur: geçişler, güncelleme satırları,
// bloklayan linkler ve olay zamanları. [from, to) sıfırdan farklıysa Facts.EventInRange o aralıkta maddeye ait bir olay olup olmadığını söyler.
func (s *Store) WorkItemFacts(ctx context.Context, from, to time.Time) (map[string]*workitems.Facts, error) {
	return s.workItemFacts(ctx, "", from, to)
}

// WorkItemFactsFor tek bir maddenin geçmişini okur (madde sayfası); madde hiçbir şey yazmadıysa boş Facts döner.
func (s *Store) WorkItemFactsFor(ctx context.Context, key string) (workitems.Facts, error) {
	all, err := s.workItemFacts(ctx, key, time.Time{}, time.Time{})
	if err != nil {
		return workitems.Facts{}, err
	}
	if f, ok := all[key]; ok {
		return *f, nil
	}
	return workitems.Facts{}, nil
}

// workItemFacts key boş değilse yalnız o maddeyi okur.
func (s *Store) workItemFacts(ctx context.Context, only string, from, to time.Time) (map[string]*workitems.Facts, error) {
	// scope sorguya "key = ?" süzgeci ekler (tek madde); col kolon adıdır (olaylarda work_item).
	scope := func(query, col string, existingWhere bool) (string, []any) {
		if only == "" {
			return query, nil
		}
		join := " WHERE "
		if existingWhere {
			join = " AND "
		}
		return query + join + col + "=?", []any{only}
	}
	out := map[string]*workitems.Facts{}
	facts := func(key string) *workitems.Facts {
		f, ok := out[key]
		if !ok {
			f = &workitems.Facts{}
			out[key] = f
		}
		return f
	}

	query, args := scope(`SELECT id,key,at,from_status,to_status,actor,source FROM work_item_transitions`, "key", false)
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY at, id`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t struct {
			id                               int64
			key, at, from, to, actor, source string
		}
		if err = rows.Scan(&t.id, &t.key, &t.at, &t.from, &t.to, &t.actor, &t.source); err != nil {
			rows.Close()
			return nil, err
		}
		f := facts(t.key)
		f.Transitions = append(f.Transitions, domain.WorkItemTransition{ID: t.id, Key: t.key, At: parseTime(t.at), FromStatus: t.from, ToStatus: t.to, Actor: t.actor, Source: t.source})
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}

	query, args = scope(`SELECT id,key,at,session_id,source,changes,summary FROM work_item_updates`, "key", false)
	rows, err = s.db.QueryContext(ctx, query+` ORDER BY at, id`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		u, scanErr := scanWorkItemUpdate(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		f := facts(u.Key)
		f.Updates = append(f.Updates, u)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}

	query, args = scope(`SELECT key,added_at,since FROM work_item_refs WHERE relation='blocked_by'`, "key", true)
	rows, err = s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var key, added, since string
		if err = rows.Scan(&key, &added, &since); err != nil {
			rows.Close()
			return nil, err
		}
		f := facts(key)
		f.Refs = append(f.Refs, domain.WorkItemRef{Key: key, Relation: domain.RelationBlockedBy, AddedAt: parseTime(added), Since: since})
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}

	query, args = scope(`SELECT work_item, MIN(at) FROM agent_events WHERE work_item<>'' AND `+realActivity, "work_item", true)
	rows, err = s.db.QueryContext(ctx, query+` GROUP BY work_item`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var key, first string
		if err = rows.Scan(&key, &first); err != nil {
			rows.Close()
			return nil, err
		}
		facts(key).FirstEventAt = parseTime(first)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}

	if !from.IsZero() && !to.IsZero() {
		rows, err = s.db.QueryContext(ctx, `SELECT DISTINCT work_item FROM agent_events WHERE work_item<>'' AND at>=? AND at<? AND `+realActivity, agentTS(from), agentTS(to))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var key string
			if err = rows.Scan(&key); err != nil {
				rows.Close()
				return nil, err
			}
			facts(key).EventInRange = true
		}
		if err = rows.Close(); err != nil {
			return nil, err
		}
	}
	return out, nil
}
