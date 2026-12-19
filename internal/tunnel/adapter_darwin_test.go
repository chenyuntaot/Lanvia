package tunnel

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopAuthorizationReportsHelperLaunchFailure(t *testing.T) {
	// Run the actual script with a missing executable and no privilege prompt.
	// After macOS grants authority, the same shell error must reach Lanvia.
	script := strings.ReplaceAll(authorizationScript, " with administrator privileges", "")
	missing := filepath.Join(t.TempDir(), "missing helper")
	output, err := exec.Command("/usr/bin/osascript", "-e", script, missing, "unused socket", "desktop", "501").CombinedOutput()
	if err == nil || !strings.Contains(string(output), "missing helper") {
		t.Fatalf("network helper startup failure was hidden: err = %v, output = %q", err, output)
	}
}
