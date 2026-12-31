package agents

import (
	"strings"
	"testing"
)

func TestScanLineSkipsForksSyntheticToolOutputAndReminders(t *testing.T) {
	user := `{"type":"user","timestamp":"2026-12-31T10:00:00Z","message":{"role":"user","content":"<system-reminder>gizli kural</system-reminder>\n<task-notification>çıktı</task-notification> Ödeme bozuk mu?"}}`
	if line, ok := ParseScanLine([]byte(user), false); !ok || line.Text != "Ödeme bozuk mu?" || line.Model != "" {
		t.Fatalf("%+v %v", line, ok)
	}
	answer := `{"type":"assistant","timestamp":"2026-12-31T10:00:01Z","message":{"id":"m1","model":"claude-opus-5-6-20260101","content":[{"type":"thinking","thinking":"düşünce"},{"type":"text","text":"Bakıyorum"},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}],"usage":{"input_tokens":2,"cache_creation_input_tokens":30,"cache_creation":{"ephemeral_5m_input_tokens":10,"ephemeral_1h_input_tokens":20},"cache_read_input_tokens":40,"output_tokens":5}}}`
	line, ok := ParseScanLine([]byte(answer), false)
	if !ok || line.Text != "Bakıyorum" || line.Model != "claude-opus-5-6" || line.MessageID != "m1" || line.Tokens.Write5m != 10 || line.Tokens.Write1h != 20 || line.Tokens.CacheRead != 40 || line.Tokens.Output != 5 {
		t.Fatalf("%+v %v", line, ok)
	}
	if helper, ok := ParseScanLine([]byte(answer), true); !ok || helper.Text != "" || helper.Model == "" {
		t.Fatalf("yardımcı = %+v", helper)
	}
	for _, skipped := range []string{
		strings.Replace(answer, `"type":"assistant"`, `"forkedFrom":{"sessionId":"x"},"type":"assistant"`, 1),
		strings.Replace(answer, `claude-opus-5-6-20260101`, `<synthetic>`, 1),
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"sır"}]}}`,
		`{"type":"user","isMeta":true,"message":{"content":"meta"}}`,
		`{"type":"user","isSidechain":true,"message":{"content":"yan"}}`,
		`{"type":"system","message":{"content":"x"}}`,
		`bozuk "type":"user"`,
	} {
		if line, ok := ParseScanLine([]byte(skipped), false); ok {
			t.Errorf("atlanmadı: %s -> %+v", skipped, line)
		}
	}
}

func TestLineReaderLeavesAnUnfinishedLine(t *testing.T) {
	long := strings.Repeat("x", 200<<10)
	r := NewLineReader(strings.NewReader("a\n" + long + "\nyarım"))
	var sizes []int64
	for {
		_, size, ok := r.Next()
		if !ok {
			break
		}
		sizes = append(sizes, size)
	}
	if len(sizes) != 2 || sizes[0] != 2 || sizes[1] != int64(len(long)+1) {
		t.Fatalf("%v", sizes)
	}
}
