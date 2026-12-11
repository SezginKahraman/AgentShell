package connectors

import (
	"os"
	"testing"

	"github.com/agentshell/agentshell/internal/connectors/connectortest"
)

// Test ikilisi kendini yeniden çalıştırarak sahte stdio MCP sunucusu olur.
func TestMain(m *testing.M) {
	connectortest.MaybeServeStdio()
	os.Exit(m.Run())
}
