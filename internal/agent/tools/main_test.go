package tools_test

import (
	"os"
	"testing"

	"github.com/jpatters/home-calendar/internal/agent/tools"
)

// TestMain lets this test binary serve as run_code's sandbox, as the server
// binary does.
func TestMain(m *testing.M) {
	tools.ServeSandboxIfAsked()
	os.Exit(m.Run())
}
