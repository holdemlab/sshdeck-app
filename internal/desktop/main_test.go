package desktop_test

import (
	"os"
	"testing"

	"github.com/holdemlab/sshdeck-app/internal/testenv"
)

// No test may reach the user's session bus: the address points nowhere, and
// without XDG_RUNTIME_DIR nothing finds /run/user/<uid>/bus either.
func TestMain(m *testing.M) {
	os.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/sshdeck-test-bus")
	os.Unsetenv("XDG_RUNTIME_DIR")
	os.Exit(testenv.Main(m))
}
