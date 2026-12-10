#!/bin/sh
# Sahte claude: kayıtlı stream-json satırlarını yeniden oynatır (gerçek claude hiçbir testte çalışmaz).
# Sahte olan, stdin'den gelen satırlara göre yanıt verir; FAKE_LOG dosyasına argv ve stdin satırlarını yazar.
[ "$1" = "--version" ] && { echo "2.1.340 (Claude Code)"; exit 0; }
dir="$(dirname "$0")"
log="${FAKE_LOG:-/dev/null}"
echo "ARGV $*" >> "$log"

# FAKE_MODE sınır testleri içindir: stdin'i okumayan, SIGTERM'i yok sayan, stdout'u torunla tutan süreçler.
case "$FAKE_MODE" in
  stall) exec sleep 60 ;;
  stubborn) echo "PID $$" >> "$log"; trap '' TERM; sleep 60 & while :; do sleep 1; done ;;
  closestdin) exec 0<&-; exec sleep 5 ;;
  orphan) sleep 4 & exit 0 ;;
esac

request_id() { printf '%s' "$1" | sed -n 's/.*"request_id":"\([^"]*\)".*/\1/p'; }

while IFS= read -r line; do
  echo "STDIN $line" >> "$log"
  case "$line" in
    *'"subtype":"initialize"'*)
      sed "s/__INIT_ID__/$(request_id "$line")/" "$dir/init-response.json" ;;
    *'"subtype":"set_permission_mode"'*)
      mode="$(printf '%s' "$line" | sed -n 's/.*"mode":"\([^"]*\)".*/\1/p')"
      if [ -n "$FAKE_REJECT_MODE" ]; then
        printf '{"type":"control_response","response":{"subtype":"error","request_id":"%s","error":"Cannot set permission mode","error_code":"invalid_mode"}}\n' "$(request_id "$line")"
      else
        printf '{"type":"control_response","response":{"subtype":"success","request_id":"%s","response":{"mode":"%s"}}}\n' "$(request_id "$line")" "$mode"
        printf '{"type":"system","subtype":"status","status":null,"permissionMode":"%s"}\n' "$mode"
      fi ;;
    *'"subtype":"interrupt"'*)
      sed "s/__INT_ID__/$(request_id "$line")/" "$dir/interrupt-ack.json"
      cat "$dir/turn-aborted.jsonl" ;;
    *'"type":"user"'*)
      cat "$dir/system-init.json"
      case "$line" in
        *FAILNOW*)
          echo "boom: claude failed to start the turn" >&2
          exit 3 ;;
        *SLOW*)
          # Tur açık kalır: yalnız ilk assistant satırı gelir, sonuç interrupt'tan sonra.
          head -n 1 "$dir/turn-text.jsonl" ;;
        *UNSUPPORTED*)
          echo '{"type":"control_request","request_id":"req-unsupported-1","request":{"subtype":"hook_callback","callback_id":"x"}}'
          cat "$dir/turn-text.jsonl" ;;
        *NEEDAPPROVAL*)
          # Gerçek 2.1.340 Write isteği ve gerçek allow/deny sonrası turlar.
          sed "s/__APPROVAL_ID__/req-approval-1/" "$dir/approval-request.json"
          IFS= read -r decision
          echo "STDIN $decision" >> "$log"
          case "$decision" in
            *'"behavior":"allow"'*) cat "$dir/turn-write-allowed.jsonl" ;;
            *) cat "$dir/turn-write-denied.jsonl" ;;
          esac ;;
        *NEEDSECRET*)
          # Sentezlenmiş Bash isteği: girdide sır var (özet maskeleme testi).
          sed "s/__APPROVAL_ID__/req-approval-1/" "$dir/approval-secret-request.json"
          IFS= read -r decision
          echo "STDIN $decision" >> "$log"
          cat "$dir/turn-tool.jsonl" ;;
        *ASKQ*)
          sed "s/__ASK_ID__/req-ask-1/" "$dir/ask-question-request.json"
          IFS= read -r decision
          echo "STDIN $decision" >> "$log"
          cat "$dir/turn-text.jsonl" ;;
        *)
          cat "$dir/turn-text.jsonl" ;;
      esac ;;
  esac
done
