package platform

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/agentshell/agentshell/internal/domain"
)

// DiskSpace, path'in bulunduğu birimdeki boş ve toplam alanı bayt olarak döner.
// Boş alan, root olmayan süreçlerin kullanabildiği miktardır (Bavail).
func DiskSpace(path string) (free, total uint64, err error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, 0, err
	}
	blockSize := uint64(stat.Bsize)
	return uint64(stat.Bavail) * blockSize, uint64(stat.Blocks) * blockSize, nil
}

// StartToken distinguishes a process from a later process that reuses its PID.
func StartToken(ctx context.Context, pid int) string {
	out, err := exec.CommandContext(ctx, "ps", "-o", "lstart=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func Alive(pid int, token string) bool {
	if pid <= 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	current := StartToken(ctx, pid)
	return current != "" && (token == "" || current == token)
}

// maxCommandBytes saklanan süreç komut satırının üst sınırıdır; çok uzun satırlar her poll'da veritabanını şişirir.
const maxCommandBytes = 2048

// truncateCommand komutu maxCommandBytes'a kısaltır ve sona "…" ekler. UTF-8 karakterini ortadan bölmez.
func truncateCommand(command string) string {
	if len(command) <= maxCommandBytes {
		return command
	}
	cut := maxCommandBytes
	for cut > 0 && !utf8.RuneStart(command[cut]) {
		cut--
	}
	return command[:cut] + "…"
}

// Processes returns the processes in pgid. ps is available on both supported platforms.
func Processes(ctx context.Context, pgid int) ([]domain.Process, error) {
	groups, err := ProcessGroups(ctx, map[int]bool{pgid: true})
	return groups[pgid], err
}

// ProcessGroups returns the processes of every wanted group with a single ps call.
func ProcessGroups(ctx context.Context, wanted map[int]bool) (map[int][]domain.Process, error) {
	result := map[int][]domain.Process{}
	if len(wanted) == 0 {
		return result, nil
	}
	out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=,pgid=,%cpu=,rss=,command=").Output()
	if err != nil {
		return nil, err
	}
	s := bufio.NewScanner(strings.NewReader(string(out)))
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) < 6 {
			continue
		}
		p, _ := strconv.Atoi(f[0])
		pp, _ := strconv.Atoi(f[1])
		pg, _ := strconv.Atoi(f[2])
		if pg <= 0 || !wanted[pg] {
			continue
		}
		cpu, _ := strconv.ParseFloat(f[3], 64)
		rss, _ := strconv.ParseInt(f[4], 10, 64)
		result[pg] = append(result[pg], domain.Process{PID: p, PPID: pp, PGID: pg, CPUPercent: cpu, MemoryBytes: rss * 1024, Command: truncateCommand(strings.Join(f[5:], " "))})
	}
	return result, s.Err()
}

// Listeners uses lsof when available. Failure is non-fatal because lsof is optional on Linux; a scan that was cut short is an error, not an empty list.
func Listeners(ctx context.Context, pids map[int]bool) ([]domain.Listener, error) {
	if len(pids) == 0 {
		return nil, nil
	}
	if runtime.GOOS == "linux" {
		if listeners, err := procListeners(pids); err == nil {
			return listeners, nil
		}
	}
	out, err := exec.CommandContext(ctx, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-FpnPT").Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, nil
	}
	var result []domain.Listener
	var pid int
	var transport = "tcp"
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 2 {
			continue
		}
		switch line[0] {
		case 'p':
			pid, _ = strconv.Atoi(line[1:])
		case 'P':
			transport = strings.ToLower(line[1:])
		case 'n':
			if !pids[pid] {
				continue
			}
			addr, port := splitAddress(line[1:])
			if port > 0 {
				result = append(result, domain.Listener{PID: pid, Address: addr, Port: port, Transport: transport})
			}
		}
	}
	return result, nil
}

// procListeners attributes Linux listening sockets without shelling out to
// lsof. Socket inodes from the owned PIDs' fd directories are joined with the
// kernel TCP tables. Permission errors cause the caller to use its lsof fallback.
func procListeners(pids map[int]bool) ([]domain.Listener, error) {
	inodePID := map[string]int{}
	for pid := range pids {
		entries, err := os.ReadDir(filepath.Join("/proc", strconv.Itoa(pid), "fd"))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			target, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "fd", entry.Name()))
			if err != nil {
				continue
			}
			if strings.HasPrefix(target, "socket:[") && strings.HasSuffix(target, "]") {
				inodePID[strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]")] = pid
			}
		}
	}
	var out []domain.Listener
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(table)
		if err != nil {
			return nil, err
		}
		scan := bufio.NewScanner(f)
		first := true
		for scan.Scan() {
			if first {
				first = false
				continue
			}
			fields := strings.Fields(scan.Text())
			if len(fields) < 10 || fields[3] != "0A" {
				continue
			}
			pid, owned := inodePID[fields[9]]
			if !owned {
				continue
			}
			address, port := parseProcAddress(fields[1])
			if port > 0 {
				out = append(out, domain.Listener{PID: pid, Address: address, Port: port, Transport: "tcp"})
			}
		}
		err = scan.Err()
		_ = f.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
func parseProcAddress(value string) (string, int) {
	parts := strings.SplitN(value, ":", 2)
	if len(parts) != 2 {
		return "", 0
	}
	port64, err := strconv.ParseInt(parts[1], 16, 32)
	if err != nil {
		return "", 0
	}
	hexAddr := parts[0]
	if len(hexAddr) == 8 {
		bytes := make([]byte, 4)
		for i := 0; i < 4; i++ {
			v, e := strconv.ParseUint(hexAddr[i*2:i*2+2], 16, 8)
			if e != nil {
				return "", 0
			}
			bytes[3-i] = byte(v)
		}
		return net.IP(bytes).String(), int(port64)
	}
	if strings.Trim(hexAddr, "0") == "" {
		return "::", int(port64)
	}
	return hexAddr, int(port64)
}

func splitAddress(s string) (string, int) {
	s = strings.TrimSuffix(s, " (LISTEN)")
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return s, 0
	}
	p, _ := strconv.Atoi(s[i+1:])
	return strings.Trim(s[:i], "[]"), p
}

func PortAvailable(port int) bool {
	if port < 1 || port > 65535 {
		return false
	}
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = l.Close()
	return true
}

// PortListening checks observable TCP health without claiming ownership. It is
// used for detached/external resources whose processes are outside the managed
// process group.
func PortListening(port int) bool {
	return PortOpen(port, "tcp")
}

// PortOpen reports whether the given TCP or UDP port is currently bound on
// localhost. UDP cannot be dialed, so a failed bind is treated as in-use.
func PortOpen(port int, protocol string) bool {
	if port < 1 || port > 65535 {
		return false
	}
	if strings.EqualFold(protocol, "udp") {
		return udpPortBound(port)
	}
	for _, host := range []string{"127.0.0.1", "::1"} {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 150*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return true
		}
	}
	return false
}

func udpPortBound(port int) bool {
	for _, host := range []string{"127.0.0.1", "::1"} {
		conn, err := net.ListenPacket("udp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err != nil {
			if host == "::1" && ipv6Unavailable(err) {
				continue
			}
			return true
		}
		_ = conn.Close()
	}
	return false
}

func ipv6Unavailable(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "cannot assign requested address") ||
		strings.Contains(msg, "no route to host") ||
		strings.Contains(msg, "protocol not supported") ||
		strings.Contains(msg, "address family not supported") ||
		strings.Contains(msg, "network is unreachable")
}
