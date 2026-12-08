package platform

import (
	"net"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDiskSpaceReportsFreeAndTotal(t *testing.T) {
	free, total, err := DiskSpace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if total == 0 || free > total {
		t.Fatalf("free=%d total=%d", free, total)
	}
	if _, _, err := DiskSpace("/nonexistent/agentshell-disk-test"); err == nil {
		t.Fatal("missing path must return an error")
	}
}

func TestTruncateCommandCapsLongCommandLines(t *testing.T) {
	if got := truncateCommand("short"); got != "short" {
		t.Fatalf("short command changed: %q", got)
	}
	long := strings.Repeat("a", 5000)
	got := truncateCommand(long)
	if len(got) != maxCommandBytes+len("…") || !strings.HasSuffix(got, "…") {
		t.Fatalf("len=%d suffix=%q", len(got), got[len(got)-4:])
	}
	// Çok baytlı karakter sınırda bölünmemeli.
	multi := strings.Repeat("ş", 3000)
	if cut := truncateCommand(multi); !utf8.ValidString(cut) {
		t.Fatal("truncation split a UTF-8 character")
	}
}

func TestParseProcAddress(t *testing.T) {
	address, port := parseProcAddress("0100007F:1F90")
	if address != "127.0.0.1" || port != 8080 {
		t.Fatalf("got %s:%d", address, port)
	}
	address, port = parseProcAddress("00000000000000000000000000000000:0050")
	if address != "::" || port != 80 {
		t.Fatalf("got %s:%d", address, port)
	}
}

func TestPortListeningChecksObservableTCPHealth(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if !PortListening(port) {
		t.Fatal("open TCP port was not detected")
	}
	_ = listener.Close()
	if PortListening(port) {
		t.Fatal("closed TCP port was reported listening")
	}
}

func TestPortOpenDetectsBoundUDPPorts(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	if !PortOpen(port, "udp") {
		t.Fatal("bound UDP port was not detected")
	}
	_ = conn.Close()
	if PortOpen(port, "udp") {
		t.Fatal("closed UDP port was reported bound")
	}
	if PortOpen(port, "tcp") {
		t.Fatal("UDP-only port was reported as TCP listening")
	}
}
