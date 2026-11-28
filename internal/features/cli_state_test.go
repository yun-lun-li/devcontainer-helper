package features_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var cliStatePaths = map[string][]string{
	"claude-cli": {".claude", ".claude.json"},
	"codex-cli":  {".codex"},
	"agy":        {".gemini"},
}

var cliLinkedPaths = map[string][]string{
	"claude-cli": {".claude", ".claude.json"},
	"codex-cli":  {".codex/auth.json", ".codex/config.toml", ".codex/AGENTS.md", ".codex/skills", ".codex/sessions", ".codex/archived_sessions", ".codex/history.jsonl", ".codex/session_index.jsonl"},
	"agy":        {".gemini"},
}

func TestCLIStateMounts(t *testing.T) {
	for feature, names := range cliStatePaths {
		t.Run(feature, func(t *testing.T) {
			assertCLIStateMounts(t, feature, names)
		})
	}
}

func assertCLIStateMounts(t *testing.T, feature string, names []string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("assets", feature, "devcontainer-feature.json"))
	if err != nil {
		t.Fatal(err)
	}
	var metadata struct {
		Mounts         []struct{ Source, Target, Type string }
		Customizations struct {
			DCH struct{ InitializeCommand string }
		}
	}
	if err := json.Unmarshal(data, &metadata); err != nil {
		t.Fatal(err)
	}
	if len(metadata.Mounts) != len(names) {
		t.Fatalf("mounts = %v", metadata.Mounts)
	}
	for i, name := range names {
		mount := metadata.Mounts[i]
		if mount.Source != "${localEnv:HOME}/"+name || mount.Target != "/mnt/dch/user-state/"+name || mount.Type != "bind" {
			t.Fatalf("incorrect mount for %s: %+v", name, mount)
		}
	}
	if metadata.Customizations.DCH.InitializeCommand != `sh "$DCH_FEATURE_DIR/initialize.sh"` {
		t.Fatalf("missing host initialization: %+v", metadata)
	}
}

func TestCLIStateInitializationPreservesHostData(t *testing.T) {
	for feature, names := range cliStatePaths {
		t.Run(feature, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			runCLIStateScript(t, feature, "initialize.sh")
			assertStateDirectory(t, filepath.Join(home, names[0]))
			path := filepath.Join(home, names[0], "existing-state")
			if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			runCLIStateScript(t, feature, "initialize.sh")
			assertStateContents(t, path, "keep")
		})
	}
}

func TestClaudeStateInitializationPreservesConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	runCLIStateScript(t, "claude-cli", "initialize.sh")
	path := filepath.Join(home, ".claude.json")
	assertStateContents(t, path, "{}\n")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("config permissions = %o", info.Mode().Perm())
	}
	if err := os.WriteFile(path, []byte(`{"existing":"keep"}`), 0600); err != nil {
		t.Fatal(err)
	}
	runCLIStateScript(t, "claude-cli", "initialize.sh")
	assertStateContents(t, path, `{"existing":"keep"}`)
}

func TestClaudeStateInitializationRejectsDirectoryAsConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.Mkdir(filepath.Join(home, ".claude.json"), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", filepath.Join("assets", "claude-cli", "initialize.sh"))
	if output, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("accepted config directory: %s", output)
	}
}

func TestCodexStateInitializationCreatesPrivateSkillsDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	runCLIStateScript(t, "codex-cli", "initialize.sh")
	skillsDir := filepath.Join(home, ".codex", "skills")
	assertStateDirectory(t, skillsDir)
	path := filepath.Join(skillsDir, "existing-skill")
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	runCLIStateScript(t, "codex-cli", "initialize.sh")
	assertStateContents(t, path, "keep")
}

func TestCLIStateLinksUseContainerUserHome(t *testing.T) {
	for feature, names := range cliLinkedPaths {
		t.Run(feature, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("_REMOTE_USER_HOME", home)
			runCLIStateScript(t, feature, "configure.sh")
			runCLIStateScript(t, feature, "configure.sh")
			if feature == "codex-cli" {
				assertStateDirectory(t, filepath.Join(home, ".codex"))
			}
			for _, name := range names {
				target, err := os.Readlink(filepath.Join(home, name))
				if err != nil {
					t.Fatal(err)
				}
				if target != "/mnt/dch/user-state/"+name {
					t.Fatalf("incorrect state link for %s: %s", name, target)
				}
			}
		})
	}
}

func TestCLIStateLinksPreserveExistingImageData(t *testing.T) {
	for feature, names := range cliStatePaths {
		t.Run(feature, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("_REMOTE_USER_HOME", home)
			path := filepath.Join(home, names[0])
			if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", filepath.Join("assets", feature, "configure.sh"))
			if output, err := cmd.CombinedOutput(); err == nil {
				t.Fatalf("replaced existing image state: %s", output)
			}
			assertStateContents(t, path, "keep")
		})
	}
}

func TestCodexStateLinksPreserveExistingSymlinkAndEntryData(t *testing.T) {
	t.Run("existing-symlink-dir", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("_REMOTE_USER_HOME", home)
		link := filepath.Join(home, ".codex")
		if err := os.Symlink("/some/other/path", link); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", filepath.Join("assets", "codex-cli", "configure.sh"))
		if output, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("replaced existing .codex symlink: %s", output)
		}
		target, err := os.Readlink(link)
		if err != nil || target != "/some/other/path" {
			t.Fatalf("symlink changed: %q, %v", target, err)
		}
	})
	t.Run("existing-config-file", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("_REMOTE_USER_HOME", home)
		codexDir := filepath.Join(home, ".codex")
		if err := os.Mkdir(codexDir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(codexDir, "config.toml")
		if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", filepath.Join("assets", "codex-cli", "configure.sh"))
		if output, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("replaced existing codex config: %s", output)
		}
		assertStateContents(t, path, "keep")
	})
}

func runCLIStateScript(t *testing.T, feature, name string) {
	t.Helper()
	cmd := exec.Command("sh", filepath.Join("assets", feature, name))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s/%s: %v\n%s", feature, name, err, output)
	}
}

func assertStateDirectory(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 {
		t.Fatalf("expected private directory at %s: %v", path, info.Mode())
	}
}

func assertStateContents(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != want {
		t.Fatalf("%s: contents changed", path)
	}
}

func TestCodexHistoryInitializationPreservesHostData(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	runCLIStateScript(t, "codex-cli", "initialize.sh")
	for _, name := range []string{"sessions", "archived_sessions"} {
		assertStateDirectory(t, filepath.Join(home, ".codex", name))
	}
	for _, name := range []string{"history.jsonl", "session_index.jsonl"} {
		path := filepath.Join(home, ".codex", name)
		assertStateContents(t, path, "")
		if err := os.WriteFile(path, []byte("existing history\n"), 0600); err != nil {
			t.Fatal(err)
		}
		runCLIStateScript(t, "codex-cli", "initialize.sh")
		assertStateContents(t, path, "existing history\n")
	}
}

func TestCodexConversationsSurviveContainerReplacement(t *testing.T) {
	host := t.TempDir()
	t.Setenv("HOME", host)
	runCLIStateScript(t, "codex-cli", "initialize.sh")
	script, err := os.ReadFile(filepath.Join("assets", "codex-cli", "configure.sh"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "configure.sh")
	script = []byte(strings.ReplaceAll(string(script), "/mnt/dch/user-state", host))
	if err := os.WriteFile(path, script, 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		home := t.TempDir()
		t.Setenv("_REMOTE_USER_HOME", home)
		if output, err := exec.Command("sh", path).CombinedOutput(); err != nil {
			t.Fatalf("configure: %v\n%s", err, output)
		}
		conversation := filepath.Join(home, ".codex", "sessions", "project-conversation.jsonl")
		if i == 0 {
			if err := os.WriteFile(conversation, []byte("project conversation"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		assertStateContents(t, conversation, "project conversation")
	}
}
