package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/domain"
)

const stepCols = `key,id,position,title,status,url,note,done_at,ref`

// txSteps maddenin adımlarını sırasıyla okur; yoksa boş dizi.
func txSteps(ctx context.Context, q refQueryer, key string) ([]domain.WorkItemStep, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+stepCols+` FROM work_item_steps WHERE key=? ORDER BY position`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.WorkItemStep{}
	for rows.Next() {
		var step domain.WorkItemStep
		var k, done string
		if err = rows.Scan(&k, &step.ID, &step.Position, &step.Title, &step.Status, &step.URL, &step.Note, &done, &step.Ref); err != nil {
			return nil, err
		}
		if t := parseTime(done); done != "" && !t.IsZero() {
			step.DoneAt = &t
		}
		out = append(out, step)
	}
	return out, rows.Err()
}

// WorkItemSteps maddenin adımlarını sırasıyla döner; yoksa boş dizi.
func (s *Store) WorkItemSteps(ctx context.Context, key string) ([]domain.WorkItemStep, error) {
	return txSteps(ctx, s.db, key)
}

// WorkItemStepsAll bütün maddelerin adımlarını tek sorguyla okur (tahta kartı "Adım 2/3" için).
func (s *Store) WorkItemStepsAll(ctx context.Context) (map[string][]domain.WorkItemStep, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+stepCols+` FROM work_item_steps ORDER BY key, position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]domain.WorkItemStep{}
	for rows.Next() {
		var step domain.WorkItemStep
		var key, done string
		if err = rows.Scan(&key, &step.ID, &step.Position, &step.Title, &step.Status, &step.URL, &step.Note, &done, &step.Ref); err != nil {
			return nil, err
		}
		if t := parseTime(done); done != "" && !t.IsZero() {
			step.DoneAt = &t
		}
		out[key] = append(out[key], step)
	}
	return out, rows.Err()
}

// stepSymbols adım durumunun satırdaki kısa işaretidir.
var stepSymbols = map[string]string{domain.StepTodo: "○", domain.StepCurrent: "●", domain.StepDone: "✓", domain.StepSkipped: "–", domain.StepBlocked: "!"}

// stepsText adımların güncelleme satırındaki özetidir: "SQL Request 1 ✓ · Deployment ● · SQL Request 2 ○".
func stepsText(steps []domain.WorkItemStep) string {
	if len(steps) == 0 {
		return "(adım yok)"
	}
	parts := make([]string, len(steps))
	for i, step := range steps {
		parts[i] = step.Title + " " + stepSymbols[step.Status]
	}
	return strings.Join(parts, " · ")
}

func sameSteps(a, b []domain.WorkItemStep) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Title != b[i].Title || a[i].Status != b[i].Status || a[i].URL != b[i].URL || a[i].Note != b[i].Note || a[i].Ref != b[i].Ref {
			return false
		}
	}
	return true
}

// applyStepPatch adım listesine yazımı uygular: SetSteps listeyi değiştirir (kimliksiz adım başlığa göre var olanla eşlenir, böylece kimlik ve bitiş anı korunur),
// Step tek adımın durumunu değiştirir (başka bir adım current olunca önceki current todo'ya döner). done durumuna ilk geçişte bitiş anı yazılır.
func applyStepPatch(current []domain.WorkItemStep, patch domain.WorkItemRecordPatch, refs []domain.WorkItemRef, at time.Time) ([]domain.WorkItemStep, error) {
	next := append([]domain.WorkItemStep(nil), current...)
	nextID := 1
	for _, step := range current {
		if n, err := strconv.Atoi(step.ID); err == nil && n >= nextID {
			nextID = n + 1
		}
	}
	if patch.SetSteps {
		if len(patch.Steps) > domain.StepsMax {
			return nil, fmt.Errorf("%w: en çok %d adım olabilir", domain.ErrWorkItemStep, domain.StepsMax)
		}
		used := map[string]bool{}
		byID := map[string]domain.WorkItemStep{}
		byTitle := map[string]domain.WorkItemStep{}
		for _, step := range current {
			byID[step.ID] = step
			byTitle[strings.ToLower(step.Title)] = step
		}
		next = make([]domain.WorkItemStep, 0, len(patch.Steps))
		for _, input := range patch.Steps {
			in, err := domain.NormalizeStepInput(input)
			if err != nil {
				return nil, err
			}
			existing, found := domain.WorkItemStep{}, false
			if in.ID != "" {
				existing, found = byID[in.ID]
			}
			if !found {
				existing, found = byTitle[strings.ToLower(in.Title)]
			}
			if found && used[existing.ID] {
				found = false
			}
			step := domain.WorkItemStep{Title: in.Title, Status: in.Status, URL: in.URL, Note: in.Note}
			// Adımın linki: ham değer maddenin linklerine çözülür, "none" kaldırır, boş değer eşlenen adımın bağını korur.
			switch {
			case strings.EqualFold(in.Ref, domain.RefStyleClear):
			case in.Ref != "":
				resolved, rerr := domain.ResolveStepRef(in.Ref, refs)
				if rerr != nil {
					return nil, rerr
				}
				step.Ref = resolved
			case found:
				step.Ref = existing.Ref
			}
			if found {
				used[existing.ID] = true
				step.ID, step.DoneAt = existing.ID, existing.DoneAt
			} else {
				step.ID = strconv.Itoa(nextID)
				nextID++
			}
			next = append(next, withDoneAt(step, existing, found, at))
		}
	}
	if patch.Step != nil {
		move := *patch.Step
		status := strings.TrimSpace(move.Status)
		if status == "" {
			return nil, fmt.Errorf("%w: step için durum gerekli", domain.ErrWorkItemStep)
		}
		if _, err := domain.NormalizeStepInput(domain.WorkItemStepInput{Title: "x", Status: status}); err != nil {
			return nil, err
		}
		target := -1
		for i, step := range next {
			if (strings.TrimSpace(move.ID) != "" && step.ID == strings.TrimSpace(move.ID)) || (strings.TrimSpace(move.ID) == "" && strings.EqualFold(step.Title, strings.TrimSpace(move.Title))) {
				target = i
				break
			}
		}
		if target < 0 {
			return nil, fmt.Errorf("%w: step için adım bulunamadı (id %q, başlık %q)", domain.ErrWorkItemStep, move.ID, move.Title)
		}
		before := next[target]
		next[target].Status = status
		next[target] = withDoneAt(next[target], before, true, at)
		if status == domain.StepCurrent {
			for i := range next {
				if i != target && next[i].Status == domain.StepCurrent {
					next[i].Status = domain.StepTodo
				}
			}
		}
	}
	for i := range next {
		next[i].Position = i + 1
	}
	return next, nil
}

// withDoneAt bitiş anını durumla uyumlu tutar: done'a ilk geçişte şimdi, done'dan çıkınca silinir, değişmediyse korunur.
func withDoneAt(step, previous domain.WorkItemStep, hadPrevious bool, at time.Time) domain.WorkItemStep {
	switch {
	case step.Status != domain.StepDone:
		step.DoneAt = nil
	case hadPrevious && previous.Status == domain.StepDone && previous.DoneAt != nil:
		step.DoneAt = previous.DoneAt
	default:
		doneAt := at.UTC()
		step.DoneAt = &doneAt
	}
	return step
}
