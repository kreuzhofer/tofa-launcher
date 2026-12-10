package tofa

import (
	"bytes"
	"strings"
	"testing"
)

func TestLaunchHelpExplainsAllTargetsBeforeSetup(t *testing.T) {
	for _, arg := range []string{"-h", "--help"} {
		for _, target := range append([]string{""}, inventoryTargets...) {
			args := []string{"launch"}
			if target != "" {
				args = append(args, target)
			}
			args = append(args, arg)
			var output bytes.Buffer
			app := App{Out: &output, Dir: t.TempDir()}
			if err := app.Run(args); err != nil {
				t.Errorf("%v: %v", args, err)
				continue
			}
			if target == "" {
				for _, id := range inventoryTargets {
					if !strings.Contains(output.String(), "tofa launch "+id+" ") {
						t.Errorf("missing %s", id)
					}
				}
			} else if !strings.Contains(output.String(), "tofa launch "+target+" ") || !strings.Contains(output.String(), "--model") {
				t.Errorf("missing usage for %s", target)
			}
		}
	}
}
func TestUnknownLaunchTargetNamesAvailableClients(t *testing.T) {
	for _, args := range [][]string{{"launch"}, {"launch", "invalid"}} {
		err := (&App{Dir: t.TempDir()}).Run(args)
		if err == nil {
			t.Fatal("expected usage error")
		}
		for _, name := range inventoryTargets {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("%v: missing %s in %v", args, name, err)
			}
		}
	}
}

func TestClaudeSelectionOptions(t *testing.T) {
	fs := flags("launch claude")
	model, project, err := parseClaudeSelection(fs, []string{"--model", "test/model", "--project-id", "another-project", "--", "--print", "hello"})
	if err != nil || model != "test/model" || project != "another-project" || len(fs.Args()) != 2 {
		t.Fatal(model, project, fs.Args(), err)
	}
	for _, arg := range []string{"--model", "--project-id"} {
		if _, _, err := parseClaudeSelection(flags("launch"), []string{arg, ""}); err == nil {
			t.Errorf("accepted empty %s", arg)
		}
	}
}

func TestCodexUnavailableReasonIdentifiesMissingProtocol(t *testing.T) {
	for _, id := range []string{"google/gemma-3-27b-it", "openai/gpt-oss-120b", "zai-org/GLM-5.2"} {
		_, err := metadataFor(id)
		if err == nil || !strings.Contains(err.Error(), "missing Responses API support") {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestRemovedUnverifiedFlag(t *testing.T) {
	for _, target := range append([]string{""}, inventoryTargets...) {
		var err error
		if isClaudeTarget(target) {
			_, _, err = parseClaudeSelection(flags(target), []string{"--allow-unverified"})
		} else {
			_, err = parseLaunchOptions(target, []string{"--allow-unverified"})
		}
		if err == nil || !strings.Contains(err.Error(), "flag provided but not defined") {
			t.Errorf("%q accepted removed flag or returned wrong error: %v", target, err)
		}
	}
}
