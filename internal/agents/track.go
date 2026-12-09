package agents

import "strings"

// İzleme komutları: kullanıcı bunları bir sohbete yazınca UserPromptSubmit hook'u istemi aynen taşır.
const (
	trackCommand   = "/agentshell:track"
	untrackCommand = "/agentshell:untrack"
)

// TrackCommand istemin kırpılmış hâli /agentshell:track ya da /agentshell:untrack ise (tek başına ya da boşlukla
// ayrılmış argümanlarla) "track" veya "untrack" döner. Başka her istem ok=false verir ve başka hiçbir yönde okunmaz.
func TrackCommand(prompt string) (action string, ok bool) {
	fields := strings.Fields(prompt)
	if len(fields) == 0 {
		return "", false
	}
	switch fields[0] {
	case trackCommand:
		return "track", true
	case untrackCommand:
		return "untrack", true
	}
	return "", false
}
