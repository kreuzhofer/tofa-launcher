package tofa

import (
	"encoding/json"
	"fmt"
	"golang.org/x/sys/unix"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A separate copy of the compiled launcher owns the listener and profile.
// Only its app inventory is synthetic. Recovery runs through App.Run.
func init() {
	if os.Getenv("TOFA_PROFILE_TEST_CHILD") != "1" {
		return
	}
	claudeDesktopOSAScript = filepath.Join(os.Getenv("HOME"), "osascript")
	var err error
	if len(os.Args) == 3 && os.Args[1] == "fixture-file-interrupt" {
		mode := os.Args[2]
		var p *claudeDesktopProfile
		p, err = lockClaudeDesktopProfile()
		if err == nil {
			target := p.paths("")[ordinarySelector]
			before, after := []byte("original"), []byte("desired")
			if mode == "delete" {
				after = nil
			}
			if mode == "receipt-before-intent" || mode == "receipt-before-install" {
				target = filepath.Join(p.dir, "receipt.json")
				before = nil
				after = []byte("secret-bearing-incomplete-receipt")
			}
			p.rename = func(src, dst string, flags uint32) error {
				if mode == "receipt-before-intent" && filepath.Base(dst) == "intent" {
					os.Exit(91)
				}
				if mode == "receipt-before-install" && dst == target {
					os.Exit(91)
				}
				if mode == "replace" && dst == target || mode == "delete" && src == target {
					if err := os.WriteFile(target, []byte("concurrent edit"), 0600); err != nil {
						return err
					}
					if err := unix.RenamexNp(src, dst, flags); err != nil {
						return err
					}
					os.Exit(91)
				}
				return unix.RenamexNp(src, dst, flags)
			}
			err = p.writeFile(target, before, after)
		}
	} else if len(os.Args) == 3 && os.Args[1] == "fixture-interrupt" {
		limit, _ := strconv.Atoi(os.Args[2])
		var profile *claudeDesktopProfile
		profile, err = acquireClaudeDesktopProfile()
		if err == nil {
			os.Setenv("TOFA_TEST_STOP_WATCH", "1")
			profile.persist = func(path string, before, after []byte) error {
				err := profile.writeFile(path, before, after)
				limit--
				if err == nil && limit == 0 {
					os.Exit(91)
				}
				return err
			}
			err = profile.Activate("http://127.0.0.1:7777", "fixture", "test/model")
		}
	} else if os.Args[1] == "__claude-desktop-watch" && os.Getenv("TOFA_TEST_STOP_WATCH") == "1" {
		os.Exit(0)
	} else if len(os.Args) == 2 && os.Args[1] == "fixture-launch" {
		var listener net.Listener
		listener, err = net.Listen("tcp", "127.0.0.1:0")
		if err == nil {
			var profile *claudeDesktopProfile
			profile, err = acquireClaudeDesktopProfile()
			if err == nil {
				err = profile.Activate("http://"+listener.Addr().String(), "session-key", "test/main")
				if err == nil {
					err = profile.Verify()
				}
				if err == nil {
					fmt.Println(listener.Addr())
					for {
						time.Sleep(time.Hour)
					}
				}
			}
		}
	} else {
		err = (&App{}).Run(os.Args[1:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func TestClaudeDesktopLauncherDeath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TOFA_PROFILE_TEST_CHILD", "1")
	if err := os.WriteFile(filepath.Join(home, "osascript"), []byte("#!/bin/sh\necho false\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ordinary := filepath.Join(home, "Library/Application Support/Claude")
	if err := os.MkdirAll(ordinary, 0700); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(ordinary, "claude_desktop_config.json")
	const original = "{ \"connector\": \"existing\" }\n"
	if err := os.WriteFile(config, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	history := filepath.Join(ordinary, "history-marker")
	if err := os.WriteFile(history, []byte("existing history"), 0600); err != nil {
		t.Fatal(err)
	}
	launcher := exec.Command(os.Args[0], "fixture-launch")
	ready := filepath.Join(home, "started")
	f, err := os.Create(ready)
	if err != nil {
		t.Fatal(err)
	}
	launcher.Stdout = f
	launcher.Stderr = os.Stderr
	if err = launcher.Start(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	defer launcher.Process.Kill()
	var address string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		data, _ := os.ReadFile(ready)
		address = strings.TrimSpace(string(data))
		if address != "" {
			break
		}
	}
	if address == "" {
		t.Fatal("temporary deployment did not activate")
	}
	if err = launcher.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	launcher.Wait()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		data, _ := os.ReadFile(config)
		if string(data) == original {
			break
		}
	}
	if b, _ := os.ReadFile(config); string(b) != original {
		t.Fatal("dead launch left temporary selector")
	}
	for i := 0; i < 2; i++ {
		if output, err := exec.Command(os.Args[0], "recover", "claude-desktop").CombinedOutput(); err != nil {
			t.Fatalf("explicit recovery: %v %s", err, output)
		}
	}
	if data, _ := os.ReadFile(history); string(data) != "existing history" {
		t.Fatal("history changed")
	}
	if conn, err := net.DialTimeout("tcp", address, time.Second); err == nil {
		conn.Close()
		t.Fatal("old gateway remains live")
	}
}

func TestClaudeDesktopRecoveryPreservesModeAndConcurrentSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	old := claudeDesktopOSAScript
	claudeDesktopOSAScript = filepath.Join(home, "osascript")
	t.Cleanup(func() { claudeDesktopOSAScript = old })
	if err := os.WriteFile(claudeDesktopOSAScript, []byte("#!/bin/sh\necho false\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOFA_PROFILE_TEST_CHILD", "1")
	profile, err := acquireClaudeDesktopProfile()
	if err != nil {
		t.Fatal(err)
	}
	paths := profile.paths(profile.id)
	if err = os.MkdirAll(filepath.Dir(paths[profileLibrary]), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(paths[profileLibrary], []byte(`{"appliedId":"prior","entries":[{"id":"prior"}]}`), 0640); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(paths[profileLibrary], 0640); err != nil {
		t.Fatal(err)
	}
	if err = profile.Activate("http://127.0.0.1:7777", "fixture", "test/model"); err != nil {
		t.Fatal(err)
	}
	paths = profile.paths(profile.receipt.ID)
	if _, err = acquireClaudeDesktopProfile(); err == nil {
		t.Fatal("overlapping launch accepted")
	}
	for i, path := range paths[:thirdPartySelector] {
		raw, _ := os.ReadFile(path)
		obj, _ := claudeObject(raw)
		if i == gatewaySettings {
			obj["inferenceGatewayApiKey"] = "__sealed__:v1:YWJj"
		} else {
			obj["entries"] = append(obj["entries"].([]any), map[string]any{"id": "concurrent"})
		}
		data, _ := json.Marshal(obj)
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	// A competing source can invalidate the launch after the first write.
	rawProfile, _ := os.ReadFile(paths[gatewaySettings])
	active, _ := claudeObject(rawProfile)
	active["bootstrapUrl"] = "https://example.invalid"
	altered, _ := json.Marshal(active)
	if err = os.WriteFile(paths[gatewaySettings], altered, 0600); err != nil {
		t.Fatal(err)
	}
	if profile.Verify() == nil {
		t.Fatal("unrecognized temporary profile override passed effective verification")
	}
	if err = os.WriteFile(paths[gatewaySettings], rawProfile, 0600); err != nil {
		t.Fatal(err)
	}
	if err = profile.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(paths[gatewaySettings]); !os.IsNotExist(err) {
		t.Fatal("sealed temporary gateway profile retained")
	}
	info, err := os.Stat(paths[profileLibrary])
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatal("ordinary configuration file mode changed")
	}
	raw, _ := os.ReadFile(paths[profileLibrary])
	obj, _ := claudeObject(raw)
	if obj["appliedId"] != "prior" || len(obj["entries"].([]any)) != 2 || obj["entries"].([]any)[1].(map[string]any)["id"] != "concurrent" {
		t.Fatal("previous deployment or concurrent edit lost")
	}
}

func TestClaudeDesktopRecoveryAfterEachDurableWrite(t *testing.T) {
	for limit := 1; limit <= 6; limit++ {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("TOFA_PROFILE_TEST_CHILD", "1")
			fake := filepath.Join(home, "osascript")
			if err := os.WriteFile(fake, []byte("#!/bin/sh\necho false\n"), 0700); err != nil {
				t.Fatal(err)
			}
			ordinary := filepath.Join(home, "Library/Application Support/Claude/claude_desktop_config.json")
			if err := os.MkdirAll(filepath.Dir(ordinary), 0700); err != nil {
				t.Fatal(err)
			}
			const prior = "{ \"deploymentMode\": \"1p\", \"existing\": true }"
			if err := os.WriteFile(ordinary, []byte(prior), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "fixture-interrupt", fmt.Sprint(limit))
			if data, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != 91 {
				t.Fatalf("fixture did not stop after durable write %d: %s (%v)", limit, data, err)
			}
			// Both launcher and detached process are gone, as after a restart.
			if output, err := exec.Command(os.Args[0], "recover", "claude-desktop").CombinedOutput(); err != nil {
				t.Fatalf("fresh recovery: %s (%v)", output, err)
			}
			if raw, _ := os.ReadFile(ordinary); string(raw) != prior {
				t.Fatal("ordinary configuration changed")
			}
			third := filepath.Join(home, "Library/Application Support/Claude-3p")
			err := filepath.WalkDir(third, func(path string, d os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if !d.IsDir() {
					return fmt.Errorf("temporary configuration retained: %s", d.Name())
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestClaudeDesktopRecoveryRetainsConflictAndRecordsOutcome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TOFA_PROFILE_TEST_CHILD", "1")
	old := claudeDesktopOSAScript
	claudeDesktopOSAScript = filepath.Join(home, "osascript")
	t.Cleanup(func() { claudeDesktopOSAScript = old })
	if err := os.WriteFile(claudeDesktopOSAScript, []byte("#!/bin/sh\necho false\n"), 0700); err != nil {
		t.Fatal(err)
	}
	p, err := acquireClaudeDesktopProfile()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "diagnostics/claude-desktop")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	log, err := openClaudeDesktopDiagnostics(Store{Dir: home})
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	if err = p.SetDiagnosticLog(log, "test/model"); err != nil {
		t.Fatal(err)
	}
	if err = p.Activate("http://127.0.0.1:7777", "fixture-credential", "test/model"); err != nil {
		t.Fatal(err)
	}
	paths := p.paths(p.receipt.ID)
	if err = os.WriteFile(paths[ordinarySelector], []byte(`{"deploymentMode":"changed","setting":"private content"}`), 0600); err != nil {
		t.Fatal(err)
	}
	err = p.Close()
	if err == nil || !strings.Contains(err.Error(), "deploymentMode") {
		t.Fatalf("missing conflict: %v", err)
	}
	receipt := filepath.Join(p.dir, "receipt.json")
	if _, err = os.Stat(receipt); err != nil {
		t.Fatal("missing recovery receipt")
	}
	if err = recordClaudeDesktopPhase(log, "closed", "test/model"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log.Name())
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"fixture-credential", "private content", home} {
		if strings.Contains(string(data), value) {
			t.Fatal("private recovery data in diagnostics")
		}
	}
	if !strings.Contains(string(data), "restoration_conflict") {
		t.Fatal("missing restoration outcome")
	}
	got, _ := os.ReadFile(paths[ordinarySelector])
	if !strings.Contains(string(got), "changed") {
		t.Fatal("concurrent choice lost")
	}
}

func TestClaudeDesktopRecoveryAcrossAtomicMutation(t *testing.T) {
	for _, mode := range []string{"replace", "delete", "receipt-before-intent", "receipt-before-install"} {
		t.Run(mode, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("TOFA_PROFILE_TEST_CHILD", "1")
			config := filepath.Join(home, "Library/Application Support/Claude/claude_desktop_config.json")
			if err := os.MkdirAll(filepath.Dir(config), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(config, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "fixture-file-interrupt", mode)
			if data, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != 91 {
				t.Fatalf("fixture did not stop at atomic mutation: %q, %v", data, err)
			}
			output, err := exec.Command(os.Args[0], "recover", "claude-desktop").CombinedOutput()
			if mode == "replace" || mode == "delete" {
				if err == nil || !strings.Contains(string(output), "concurrent edit") {
					t.Fatalf("missing conflict: %s (%v)", output, err)
				}
				if got, _ := os.ReadFile(config); string(got) != "concurrent edit" {
					t.Fatal("displaced concurrent edit lost")
				}
			} else if err != nil {
				t.Fatalf("recover incomplete initial receipt: %s (%v)", output, err)
			}
			if data, err := exec.Command(os.Args[0], "recover", "claude-desktop").CombinedOutput(); err != nil {
				t.Fatalf("second recovery: %s (%v)", data, err)
			}
			journal := filepath.Join(home, "Library/Application Support/TOFA/claude-desktop-recovery")
			entries, err := os.ReadDir(journal)
			if err != nil || len(entries) != 1 || entries[0].Name() != "lease" {
				t.Fatalf("retained staging or recovery material: %v (%v)", entries, err)
			}
		})
	}
}

func TestClaudeDesktopRecoveryReconcilesUnrelatedEditDuringRestore(t *testing.T) {
	for _, metadataOnly := range []bool{false, true} {
		t.Run(fmt.Sprintf("metadataOnly=%t", metadataOnly), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("TOFA_PROFILE_TEST_CHILD", "1")
			old := claudeDesktopOSAScript
			claudeDesktopOSAScript = filepath.Join(home, "osascript")
			t.Cleanup(func() { claudeDesktopOSAScript = old })
			if err := os.WriteFile(claudeDesktopOSAScript, []byte("#!/bin/sh\necho false\n"), 0700); err != nil {
				t.Fatal(err)
			}
			p, err := acquireClaudeDesktopProfile()
			if err != nil {
				t.Fatal(err)
			}
			config := p.paths(p.id)[ordinarySelector]
			if err = os.MkdirAll(filepath.Dir(config), 0700); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(config, []byte(`{"deploymentMode":"1p","setting":"prior"}`), 0600); err != nil {
				t.Fatal(err)
			}
			if err = p.Activate("http://127.0.0.1:7777", "fixture", "test/model"); err != nil {
				t.Fatal(err)
			}
			competing := true
			p.rename = func(src, dst string, flags uint32) error {
				if dst == config && flags == unix.RENAME_SWAP && competing {
					competing = false
					if metadataOnly {
						if err := unix.Setxattr(config, "org.tofa.test", []byte("changed"), 0); err != nil {
							return err
						}
					} else if err := os.WriteFile(config, []byte(`{"deploymentMode":"3p","setting":"latest"}`), 0600); err != nil {
						return err
					}
				}
				return unix.RenamexNp(src, dst, flags)
			}
			if err = p.Close(); err != nil {
				t.Fatal(err)
			}
			raw, err := readClaudeFile(config)
			if err != nil {
				t.Fatal(err)
			}
			obj, err := claudeObject(raw)
			expected := "latest"
			if metadataOnly {
				expected = "prior"
				var value [7]byte
				if n, err := unix.Getxattr(config, "org.tofa.test", value[:]); err != nil || string(value[:n]) != "changed" {
					t.Fatal("restore lost the concurrent extended attribute", err)
				}
			}
			if err != nil || obj["deploymentMode"] != "1p" || obj["setting"] != expected {
				t.Fatal("restore lost the concurrent settings edit")
			}
		})
	}
}

func TestClaudeDesktopRetainsBothSimultaneousEdits(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	p, err := lockClaudeDesktopProfile()
	if err != nil {
		t.Fatal(err)
	}
	defer p.lock.Close()
	config := p.paths("")[ordinarySelector]
	if err = os.MkdirAll(filepath.Dir(config), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(config, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	edits := []string{"first concurrent edit", "second concurrent edit"}
	p.rename = func(src, dst string, flags uint32) error {
		if dst == config && flags == unix.RENAME_SWAP && len(edits) > 0 {
			if err := os.WriteFile(config, []byte(edits[0]), 0600); err != nil {
				return err
			}
			edits = edits[1:]
		}
		return unix.RenamexNp(src, dst, flags)
	}
	if err = p.writeFile(config, []byte("original"), []byte("proposed")); err == nil || !strings.Contains(err.Error(), "both edits retained") {
		t.Fatalf("missing ownership conflict: %v", err)
	}
	for range 2 {
		if got, _ := os.ReadFile(config); string(got) != "first concurrent edit" {
			t.Fatal("first edit lost")
		}
		if got, _ := os.ReadFile(filepath.Join(p.mutationDir(), "candidate")); string(got) != "second concurrent edit" {
			t.Fatal("second edit lost")
		}
		if err = p.finishMutation(); err == nil {
			t.Fatal("unresolved conflict discarded")
		}
	}
}

func TestClaudeDesktopPartialLaunchNeverClaimsUnwrittenSelector(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TOFA_PROFILE_TEST_CHILD", "1")
	if err := os.WriteFile(filepath.Join(home, "osascript"), []byte("#!/bin/sh\necho false\n"), 0700); err != nil {
		t.Fatal(err)
	}
	// Stop after creating the temporary gateway profile and before selecting it.
	cmd := exec.Command(os.Args[0], "fixture-interrupt", "3")
	if data, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != 91 {
		t.Fatalf("fixture did not stop: %s (%v)", data, err)
	}
	config := filepath.Join(home, "Library/Application Support/Claude/claude_desktop_config.json")
	const independent = `{"deploymentMode":"3p","setting":"another writer"}`
	if err := os.WriteFile(config, []byte(independent), 0600); err != nil {
		t.Fatal(err)
	}
	if data, err := exec.Command(os.Args[0], "recover", "claude-desktop").CombinedOutput(); err != nil {
		t.Fatalf("recovery: %s (%v)", data, err)
	}
	if raw, _ := os.ReadFile(config); string(raw) != independent {
		t.Fatal("recovery changed a selector TOFA never wrote")
	}
}
