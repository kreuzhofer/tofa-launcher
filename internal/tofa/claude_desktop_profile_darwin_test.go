package tofa

import (
	"encoding/json"
	"fmt"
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
	if len(os.Args) == 3 && os.Args[1] == "fixture-interrupt" {
		limit, _ := strconv.Atoi(os.Args[2])
		var profile *claudeDesktopProfile
		profile, err = acquireClaudeDesktopProfile()
		if err == nil {
			os.Setenv("TOFA_TEST_STOP_WATCH", "1")
			profile.persist = func(path string, before, after []byte) error {
				err := writeClaudeFile(path, before, after)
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
	paths := profile.paths("unused")
	if err = os.MkdirAll(filepath.Dir(paths[1]), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(paths[1], []byte(`{"appliedId":"prior","entries":[{"id":"prior"}]}`), 0640); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(paths[1], 0640); err != nil {
		t.Fatal(err)
	}
	if err = profile.Activate("http://127.0.0.1:7777", "fixture", "test/model"); err != nil {
		t.Fatal(err)
	}
	paths = profile.paths(profile.receipt.ID)
	if _, err = acquireClaudeDesktopProfile(); err == nil {
		t.Fatal("overlapping launch accepted")
	}
	for i, path := range paths[:2] {
		raw, _ := os.ReadFile(path)
		obj, _ := claudeObject(raw)
		if i == 0 {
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
	rawProfile, _ := os.ReadFile(paths[0])
	active, _ := claudeObject(rawProfile)
	active["bootstrapUrl"] = "https://example.invalid"
	altered, _ := json.Marshal(active)
	if err = os.WriteFile(paths[0], altered, 0600); err != nil {
		t.Fatal(err)
	}
	if profile.Verify() == nil {
		t.Fatal("unrecognized temporary profile override passed effective verification")
	}
	if err = os.WriteFile(paths[0], rawProfile, 0600); err != nil {
		t.Fatal(err)
	}
	if err = profile.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(paths[0]); !os.IsNotExist(err) {
		t.Fatal("sealed temporary gateway profile retained")
	}
	info, err := os.Stat(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatal("ordinary configuration file mode changed")
	}
	raw, _ := os.ReadFile(paths[1])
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
	if err = os.WriteFile(paths[3], []byte(`{"deploymentMode":"changed","setting":"private content"}`), 0600); err != nil {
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
	got, _ := os.ReadFile(paths[3])
	if !strings.Contains(string(got), "changed") {
		t.Fatal("concurrent choice lost")
	}
}
