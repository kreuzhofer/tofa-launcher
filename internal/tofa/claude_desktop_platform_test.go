//go:build !darwin || !arm64

package tofa

import (
	"strings"
	"testing"
)

func TestClaudeDesktopLaunchRequiresAppleSiliconMac(t *testing.T) {
	app := App{Dir: t.TempDir()}
	err := app.Run([]string{"launch", "claude-desktop", "--model", "example/model"})
	if err == nil || !strings.Contains(err.Error(), "macOS arm64") {
		t.Fatalf("launch error = %v", err)
	}
}
