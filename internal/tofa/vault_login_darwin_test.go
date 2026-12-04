package tofa

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMacKeychainPromptUsesSecurityAgentOnlyInLocalTerminal(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		terminal, consoleOwner bool
		sshVar                 string
		cancel, wantPrompt     bool
	}{
		{"local", true, true, "", false, true},
		{"cancel", true, true, "", true, true},
		{"ssh", true, true, "SSH_CONNECTION", false, false},
		{"ssh client", true, true, "SSH_CLIENT", false, false},
		{"ssh tty", true, true, "SSH_TTY", false, false},
		{"pipe", false, true, "", false, false},
		{"other desktop user", true, false, "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, key := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
				t.Setenv(key, "")
			}
			if tc.sshVar != "" {
				t.Setenv(tc.sshVar, "remote")
			}
			dir := t.TempDir()
			program := filepath.Join(dir, "security")
			capture := filepath.Join(dir, "args")
			t.Setenv("UNLOCK_TEST_CAPTURE", capture)
			script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$UNLOCK_TEST_CAPTURE\"\n"
			if tc.cancel {
				script += "exit 1\n"
			}
			if err := os.WriteFile(program, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			err := prepareMacLogin(context.Background(), program, tc.terminal, tc.consoleOwner)
			if tc.cancel {
				if err == nil || !strings.Contains(err.Error(), "security unlock-keychain") {
					t.Fatalf("missing recovery: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			args, err := os.ReadFile(capture)
			if tc.wantPrompt {
				if err != nil || string(args) != "unlock-keychain\n-u\n" {
					t.Fatalf("unlock arguments %q, err %v", args, err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("unexpected GUI helper invocation: %v", err)
			}
		})
	}
}
