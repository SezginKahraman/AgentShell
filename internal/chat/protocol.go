// Package chat panelden başlatılan Claude Code sohbetlerini çalıştırır: sohbet başına bir `claude -p` süreci (stream-json), istemler yalnız stdin'den gider,
// onaylar (can_use_tool) panele iletilir. Mesaj metni veritabanına ya da loglara yazılmaz; stdout satırları bellekte ayrıştırılıp abonelere iletilir.
package chat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/agentshell/agentshell/internal/agents"
)

// Olay türleri (Event.Type).
const (
	EventAssistant    = "assistant"     // assistant metin bloğu
	EventToolUse      = "tool_use"      // araç çağrısı
	EventToolResult   = "tool_result"   // araç sonucunun önizlemesi
	EventApproval     = "approval"      // onay bekleyen can_use_tool isteği
	EventApprovalDone = "approval_done" // onay karara bağlandı (bir sonraki olay akışı için)
	EventResult       = "result"        // tur bitti (maliyet, hata, terminal_reason)
	EventState        = "state"         // süreç durumu değişti
	EventExit         = "exit"          // süreç çıktı (hata varsa stderr kuyruğu)
	EventUserMessage  = "user_message"  // panelden gönderilen mesaj sürece yazıldı (metin taşımaz)
	EventInterrupted  = "interrupted"   // durdurma isteği gönderildi
)

// İzinli izin kipleri: boş ve "default" bayrak eklemez. auto ve dontAsk Claude Code 2.1.340'ta hem --permission-mode ile hem set_permission_mode ile doğrulandı.
// bypassPermissions (ve manual gibi diğer kipler) asla geçirilmez: bu bir boşluk değil, ilke kararıdır.
var permissionModes = map[string]bool{"": true, "default": true, "acceptEdits": true, "plan": true, "auto": true, "dontAsk": true}

// settableModes sohbet sırasında seçilebilen kiplerdir (boş değil): bypassPermissions ve --dangerously-skip-permissions hiçbir yoldan sunulmaz ya da kabul edilmez.
var settableModes = map[string]bool{"default": true, "acceptEdits": true, "plan": true, "auto": true, "dontAsk": true}

// Question AskUserQuestion aracının bir sorusudur.
type Question struct {
	Question    string   `json:"question"`
	Header      string   `json:"header,omitempty"`
	MultiSelect bool     `json:"multi_select,omitempty"`
	Options     []Option `json:"options"`
}

// Option bir soru seçeneğidir.
type Option struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Approval bekleyen bir can_use_tool isteğidir. InputSummary sınıflandırıcının maskelenmiş özetidir; Input ayrıntı görünümü içindir (8 KiB'a kesilir).
type Approval struct {
	RequestID      string          `json:"request_id"`
	ToolName       string          `json:"tool_name"`
	ToolUseID      string          `json:"tool_use_id,omitempty"`
	InputSummary   string          `json:"input_summary"`
	Input          json.RawMessage `json:"input,omitempty"`
	InputTruncated bool            `json:"input_truncated,omitempty"`
	Description    string          `json:"description,omitempty"`
	Questions      []Question      `json:"questions,omitempty"`
	At             time.Time       `json:"at"`
}

// Event abonelere iletilen tek bir olaydır.
type Event struct {
	Type           string             `json:"type"`
	SessionID      string             `json:"session_id"`
	At             time.Time          `json:"at"`
	Text           string             `json:"text,omitempty"`
	Sidechain      bool               `json:"sidechain,omitempty"`
	Tool           *agents.ToolCall   `json:"tool,omitempty"`
	Result         *agents.ToolResult `json:"result,omitempty"`
	Approval       *Approval          `json:"approval,omitempty"`
	RequestID      string             `json:"request_id,omitempty"`
	IsError        bool               `json:"is_error,omitempty"`
	TerminalReason string             `json:"terminal_reason,omitempty"`
	State          *State             `json:"state,omitempty"`
	Error          string             `json:"error,omitempty"`
}

// State bir sohbetin anlık durumudur: süreç çalışıyor mu, bir tur sürüyor mu, bekleyen onaylar, son hata ve geçerli izin kipi (default, acceptEdits, plan).
type State struct {
	Running          bool       `json:"running"`
	Turn             bool       `json:"turn"`
	PendingApprovals []Approval `json:"pending_approvals"`
	LastError        string     `json:"last_error,omitempty"`
	Mode             string     `json:"mode"`
}

// Decision bir onay isteğine verilen karardır. Behavior "allow" ya da "deny"; Message red gerekçesi; Answers AskUserQuestion yanıtlarıdır (soru -> seçilen etiket).
type Decision struct {
	Behavior string            `json:"behavior"`
	Message  string            `json:"message,omitempty"`
	Answers  map[string]string `json:"answers,omitempty"`
}

// ---- Süreçten gelen satırlar ----

type incoming struct {
	Type            string          `json:"type"`
	Subtype         string          `json:"subtype"`
	Message         json.RawMessage `json:"message"`
	ParentToolUseID *string         `json:"parent_tool_use_id"`
	RequestID       string          `json:"request_id"`
	Request         json.RawMessage `json:"request"`
	Response        json.RawMessage `json:"response"`
	IsError         bool            `json:"is_error"`
	TerminalReason  string          `json:"terminal_reason"`
	// PermissionMode system/status satırında geçerli izin kipidir (CLI kipi kendisi değiştirdiğinde de gelir, ör. plan onayından sonra).
	PermissionMode string `json:"permissionMode"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

func parseIncoming(raw []byte) (incoming, bool) {
	var line incoming
	if json.Unmarshal(raw, &line) != nil || line.Type == "" {
		return incoming{}, false
	}
	return line, true
}

// blocksOf bir mesajın içerik bloklarını döner; dize içerik ya da bozuk biçim boş döner.
func blocksOf(message json.RawMessage) []contentBlock {
	var m struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(message, &m) != nil {
		return nil
	}
	var blocks []contentBlock
	if json.Unmarshal(m.Content, &blocks) != nil {
		return nil
	}
	return blocks
}

type canUseTool struct {
	// AgentID isteyen alt ajandır; ana sohbette boştur.
	AgentID     string          `json:"agent_id"`
	Subtype     string          `json:"subtype"`
	ToolName    string          `json:"tool_name"`
	Input       json.RawMessage `json:"input"`
	ToolUseID   string          `json:"tool_use_id"`
	Description string          `json:"description"`
}

// parseApproval bir can_use_tool isteğini Approval'a çevirir; özet sınıflandırıcının maskelemesinden geçer.
func parseApproval(requestID string, request json.RawMessage, at time.Time) (Approval, bool) {
	var req canUseTool
	if json.Unmarshal(request, &req) != nil || req.Subtype != "can_use_tool" || req.ToolName == "" {
		return Approval{}, false
	}
	call := agents.NewToolCall(req.ToolUseID, req.ToolName, req.Input)
	approval := Approval{
		RequestID: requestID, ToolName: req.ToolName, ToolUseID: req.ToolUseID, InputSummary: call.InputSummary, Input: call.Input,
		InputTruncated: call.InputTruncated, Description: req.Description, At: at,
	}
	if req.ToolName == "AskUserQuestion" {
		var in struct {
			Questions []struct {
				Question    string `json:"question"`
				Header      string `json:"header"`
				MultiSelect bool   `json:"multiSelect"`
				Options     []struct {
					Label       string `json:"label"`
					Description string `json:"description"`
				} `json:"options"`
			} `json:"questions"`
		}
		if json.Unmarshal(req.Input, &in) == nil {
			for _, q := range in.Questions {
				question := Question{Question: q.Question, Header: q.Header, MultiSelect: q.MultiSelect, Options: []Option{}}
				for _, o := range q.Options {
					question.Options = append(question.Options, Option{Label: o.Label, Description: o.Description})
				}
				approval.Questions = append(approval.Questions, question)
			}
			if len(approval.Questions) > 0 {
				approval.InputSummary = "Soru: " + approval.Questions[0].Question
			}
		}
	}
	return approval, true
}

// ---- Sürece giden satırlar (her biri tek satır JSON) ----

func marshalLine(v any) []byte {
	b, _ := json.Marshal(v)
	return append(b, '\n')
}

// initializeLine Claude Code 2.1.317'den beri stream-json kipinde ilk stdin satırı olarak zorunlu olan initialize isteğidir.
func initializeLine(requestID string) []byte {
	return marshalLine(map[string]any{"type": "control_request", "request_id": requestID, "request": map[string]any{"subtype": "initialize"}})
}

// setModeLine çalışan sürecin izin kipini değiştirir (Claude Code 2.1.340'ta doğrulandı: control_response {mode} ile yanıtlar).
func setModeLine(requestID, mode string) []byte {
	return marshalLine(map[string]any{"type": "control_request", "request_id": requestID, "request": map[string]any{"subtype": "set_permission_mode", "mode": mode}})
}

func userLine(text string) []byte {
	return marshalLine(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}})
}

func interruptLine(requestID string) []byte {
	return marshalLine(map[string]any{"type": "control_request", "request_id": requestID, "request": map[string]any{"subtype": "interrupt"}})
}

// errorResponseLine desteklenmeyen bir control_request'e hata yanıtı verir (süreç yanıt beklerken takılmasın).
func errorResponseLine(requestID, message string) []byte {
	return marshalLine(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "error", "request_id": requestID, "error": message}})
}

// decisionLine bir can_use_tool isteğinin control_response'unu kurar. allow özgün girdiyi aynen geri verir (AskUserQuestion için yanıtlar eklenir);
// deny gerekçeyi taşır. Geçersiz karar hata döner.
func decisionLine(approval Approval, rawInput json.RawMessage, d Decision) ([]byte, error) {
	var inner map[string]any
	switch d.Behavior {
	case "allow":
		var input any = map[string]any{}
		if len(rawInput) > 0 {
			// Sayılar float64'e çevrilip bozulmasın (büyük tamsayılar): UseNumber ile aynen geri verilir.
			decoder := json.NewDecoder(bytes.NewReader(rawInput))
			decoder.UseNumber()
			_ = decoder.Decode(&input)
		}
		if approval.ToolName == "AskUserQuestion" {
			object, _ := input.(map[string]any)
			if object == nil {
				object = map[string]any{}
			}
			answers := map[string]string{}
			for _, q := range approval.Questions {
				if answer, ok := d.Answers[q.Question]; ok {
					answers[q.Question] = answer
				}
			}
			if len(answers) == 0 {
				return nil, fmt.Errorf("AskUserQuestion için en az bir yanıt gerekli")
			}
			object["answers"] = answers
			input = object
		}
		inner = map[string]any{"behavior": "allow", "updatedInput": input}
	case "deny":
		message := strings.TrimSpace(d.Message)
		if message == "" {
			message = "Kullanıcı reddetti"
		}
		inner = map[string]any{"behavior": "deny", "message": message}
	default:
		return nil, fmt.Errorf("behavior allow ya da deny olmalı")
	}
	return marshalLine(map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": approval.RequestID, "response": inner}}), nil
}
