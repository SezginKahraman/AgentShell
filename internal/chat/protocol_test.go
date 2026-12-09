package chat

import (
	"strings"
	"testing"
)

// allow yanıtı özgün girdiyi aynen geri verir: büyük tamsayılar float64'e çevrilip bozulmaz.
func TestDecisionLineKeepsLargeNumbers(t *testing.T) {
	line, err := decisionLine(Approval{RequestID: "r1", ToolName: "Write"}, []byte(`{"id":12345678901234567890,"path":"a"}`), Decision{Behavior: "allow"})
	if err != nil || !strings.Contains(string(line), `"id":12345678901234567890`) {
		t.Errorf("line=%s err=%v", line, err)
	}
}
