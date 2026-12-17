package features_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"dch/internal/features"
)

func TestHerdrEnableDisableAndRefresh(t *testing.T) {
	project := newHerdrTestProject(t, `{}`)
	enabled, name, err := features.HerdrSettings(project)
	if err != nil || enabled || name != "" {
		t.Fatalf("initial settings = (%v, %q, %v), want (false, \"\", nil)", enabled, name, err)
	}

	if err := features.EnableHerdr(project, "my-devbox", "my-devbox-ctr"); err != nil {
		t.Fatal(err)
	}
	enabled, name, err = features.HerdrSettings(project)
	if err != nil || !enabled || name != "my-devbox" {
		t.Fatalf("enabled settings = (%v, %q, %v), want (true, \"my-devbox\", nil)", enabled, name, err)
	}
	localConfig, err := os.ReadFile(filepath.Join(project, ".devcontainer", "devcontainer.local.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(localConfig), `"--name"`) || !strings.Contains(string(localConfig), `"my-devbox-ctr"`) {
		t.Fatalf("expected --name in devcontainer.local.json, got:\n%s", localConfig)
	}

	installScript := filepath.Join(project, ".devcontainer", ".dch", "features", "herdr", "install.sh")
	data, err := os.ReadFile(installScript)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "HC_INSTALL_DIR=/usr/local/bin") {
		t.Fatalf("unexpected install.sh content: %s", data)
	}
	if !strings.Contains(string(data), "skills/herdr-core/SKILL.md") {
		t.Fatalf("expected install.sh to fetch herdr-core SKILL.md: %s", data)
	}
	skillSyncScript := filepath.Join(project, ".devcontainer", ".dch", "features", "herdr", "install-skill.sh")
	if _, err := os.Stat(skillSyncScript); err != nil {
		t.Fatalf("missing install-skill.sh: %v", err)
	}
	postStartScript := filepath.Join(project, ".devcontainer", ".dch", "features", "herdr", "post-start.sh")
	if _, err := os.Stat(postStartScript); err != nil {
		t.Fatalf("missing post-start.sh: %v", err)
	}
	featureMeta, err := os.ReadFile(filepath.Join(project, ".devcontainer", ".dch", "features", "herdr", "devcontainer-feature.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(featureMeta), `"/usr/local/share/herdr-core/post-start.sh"`) {
		t.Fatalf("expected postStartCommand in devcontainer-feature.json, got:\n%s", featureMeta)
	}

	if err := os.WriteFile(installScript, []byte("# stale"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := features.RefreshHerdrAssets(project); err != nil {
		t.Fatal(err)
	}
	refreshed, err := os.ReadFile(installScript)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(refreshed), "HC_INSTALL_DIR=/usr/local/bin") {
		t.Fatalf("RefreshHerdrAssets did not restore install.sh: %s", refreshed)
	}

	if err := features.DisableHerdr(project); err != nil {
		t.Fatal(err)
	}
	enabled, _, err = features.HerdrSettings(project)
	if err != nil || enabled {
		t.Fatalf("after disable = (%v, %v), want (false, nil)", enabled, err)
	}
	if _, err := os.Stat(installScript); err != nil {
		t.Fatalf("disabling should retain assets: %v", err)
	}
}

func TestHerdrEnableWithEmptyMachineNameDefaultsToContainerName(t *testing.T) {
	project := newHerdrTestProject(t, `{}`)
	if err := features.EnableHerdr(project, "", "my-devbox-ctr"); err != nil {
		t.Fatal(err)
	}
	enabled, name, err := features.HerdrSettings(project)
	if err != nil || !enabled || name != "" {
		t.Fatalf("settings = (%v, %q, %v), want (true, \"\", nil)", enabled, name, err)
	}
}

func TestHerdrRejectsManualFeatureConflict(t *testing.T) {
	project := newHerdrTestProject(t, `{"features": {"./features/herdr": {}}}`)
	if _, _, err := features.HerdrSettings(project); err == nil {
		t.Fatal("expected manual Feature conflict error")
	}
}

func TestValidateHerdrMachineName(t *testing.T) {
	for _, valid := range []string{"demo", "my-project-1a2b", "app_1.dev"} {
		if err := features.ValidateHerdrMachineName(valid); err != nil {
			t.Errorf("ValidateHerdrMachineName(%q) unexpected error: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "-leading", "has space", "a/b", "bad;cmd"} {
		if err := features.ValidateHerdrMachineName(invalid); err == nil {
			t.Errorf("ValidateHerdrMachineName(%q) = nil, want error", invalid)
		}
	}
}

func TestHerdrViaCommand(t *testing.T) {
	if got := features.HerdrViaCommand("demo-1234", "vscode", "/workspaces/demo"); got != "docker exec -i -u vscode -w /workspaces/demo demo-1234 sh -c" {
		t.Fatalf("with user and workdir = %q", got)
	}
	if got := features.HerdrViaCommand("demo-1234", "", "/workspaces/demo"); got != "docker exec -i -w /workspaces/demo demo-1234 sh -c" {
		t.Fatalf("without user = %q", got)
	}
	if got := features.HerdrViaCommand("demo-1234", "", ""); got != "docker exec -i demo-1234 sh -c" {
		t.Fatalf("without user and workdir = %q", got)
	}
}

func TestEnsureHerdrMachineRegistersSkipsAndReplaces(t *testing.T) {
	binDir := t.TempDir()
	logFile := filepath.Join(binDir, "herdr.log")
	listFile := filepath.Join(binDir, "machines.json")
	writeFakeHerdrBinary(t, binDir, logFile, listFile)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// 1. Empty list -> adds machine.
	if err := os.WriteFile(listFile, []byte(`[]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := features.EnsureHerdrMachine(context.Background(), "demo-box", "demo-1234", "apie", "/workspaces/demo", &out); err != nil {
		t.Fatal(err)
	}
	gotLog := readFileString(t, logFile)
	wantAdd := "machine add --name demo-box --install --via docker exec -i -u apie -w /workspaces/demo demo-1234 sh -c"
	if !strings.Contains(gotLog, wantAdd) {
		t.Fatalf("log = %q, want %q", gotLog, wantAdd)
	}
	if got := out.String(); got != "Herdr machine demo-box registered\n" {
		t.Fatalf("output = %q, want %q", got, "Herdr machine demo-box registered\n")
	}

	// 2. Existing machine with same via (real hc MachineListResult JSON) -> skips.
	if err := os.WriteFile(logFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(listFile, []byte(`{"machines":[{"name":"demo-box","target":"docker exec -i -u apie -w /workspaces/demo demo-1234 sh -c","via":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := features.EnsureHerdrMachine(context.Background(), "demo-box", "demo-1234", "apie", "/workspaces/demo", &out); err != nil {
		t.Fatal(err)
	}
	gotLog = readFileString(t, logFile)
	if strings.Contains(gotLog, "machine add") || strings.Contains(gotLog, "machine rm") {
		t.Fatalf("expected skip, got log: %q", gotLog)
	}
	if !strings.Contains(out.String(), "already registered") {
		t.Fatalf("output = %q", out.String())
	}

	// 3. Existing machine with different target -> removes and re-adds.
	if err := os.WriteFile(logFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(listFile, []byte(`{"machines":[{"name":"demo-box","target":"docker exec -i -u root old-box sh -c","via":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := features.EnsureHerdrMachine(context.Background(), "demo-box", "demo-1234", "", "/workspaces/demo", nil); err != nil {
		t.Fatal(err)
	}
	gotLog = readFileString(t, logFile)
	if !strings.Contains(gotLog, "machine rm demo-box") || !strings.Contains(gotLog, "machine add --name demo-box --install --via docker exec -i -w /workspaces/demo demo-1234 sh -c") {
		t.Fatalf("expected replace, got log: %q", gotLog)
	}
}

func TestRemoveHerdrMachine(t *testing.T) {
	origPath := os.Getenv("PATH")
	// Missing binary on host is a no-op.
	t.Setenv("PATH", t.TempDir())
	if err := features.RemoveHerdrMachine(context.Background(), "demo-box"); err != nil {
		t.Fatalf("missing binary should be no-op, got %v", err)
	}
	if _, err := features.FindHerdrBinary(); !errors.Is(err, features.ErrHerdrNotInstalled) {
		t.Fatalf("FindHerdrBinary() = %v, want ErrHerdrNotInstalled", err)
	}

	binDir := t.TempDir()
	logFile := filepath.Join(binDir, "herdr.log")
	listFile := filepath.Join(binDir, "machines.json")
	writeFakeHerdrBinary(t, binDir, logFile, listFile)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+origPath)

	if err := os.WriteFile(listFile, []byte(`[{"name":"demo-box"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := features.RemoveHerdrMachine(context.Background(), "demo-box"); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, logFile); !strings.Contains(got, "machine rm demo-box") {
		t.Fatalf("expected machine rm, got %q", got)
	}

	// Removing a machine not in the list is a no-op.
	if err := os.WriteFile(logFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := features.RemoveHerdrMachine(context.Background(), "other-box"); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, logFile); strings.Contains(got, "machine rm") {
		t.Fatalf("unexpected machine rm: %q", got)
	}
}

func newHerdrTestProject(t *testing.T, devcontainerJSON string) string {
	t.Helper()
	project := t.TempDir()
	dir := filepath.Join(project, ".devcontainer")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "devcontainer.json"), []byte(devcontainerJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	return project
}

func writeFakeHerdrBinary(t *testing.T, dir, logFile, listFile string) {
	t.Helper()
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"" + logFile + "\"\n" +
		"if [ \"$1\" = \"machine\" ] && [ \"$2\" = \"ls\" ]; then\n" +
		"  cat \"" + listFile + "\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "herdr-core"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestHerdrInstallerInstallsBinaryAndSkill(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	localDir := filepath.Join(dir, "local")
	remoteHome := filepath.Join(dir, "remote-home")
	if err := os.MkdirAll(filepath.Join(localDir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sh", "cat", "install", "mktemp", "rm", "mkdir", "chmod", "dirname", "id", "cp", "cmp"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "apt-get"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantSkill := "---\nname: herdr-core\ndescription: test\n---\nRun hc --skill.\n"
	fakeCurl := "#!/bin/sh\n" +
		"out=\"\"\n" +
		"url=\"\"\n" +
		"while [ $# -gt 0 ]; do\n" +
		"  case \"$1\" in\n" +
		"    -o) out=\"$2\"; shift 2 ;;\n" +
		"    --retry) shift 2 ;;\n" +
		"    -*) shift ;;\n" +
		"    *) url=\"$1\"; shift ;;\n" +
		"  esac\n" +
		"done\n" +
		"case \"$url\" in\n" +
		"  */SKILL.md)\n" +
		"    cat > \"$out\" <<'EOF'\n" + wantSkill + "EOF\n" +
		"    ;;\n" +
		"  *)\n" +
		"    cat > \"$out\" <<'EOF'\n" +
		"#!/bin/sh\n" +
		"mkdir -p \"$HC_INSTALL_DIR\"\n" +
		"printf '#!/bin/sh\\necho hc 0.0.0-test\\n' > \"$HC_INSTALL_DIR/herdr-core\"\n" +
		"chmod 755 \"$HC_INSTALL_DIR/herdr-core\"\n" +
		"EOF\n" +
		"    ;;\n" +
		"esac\n"
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte(fakeCurl), 0o755); err != nil {
		t.Fatal(err)
	}

	featureDir := filepath.Join(dir, "feature")
	if err := os.MkdirAll(featureDir, 0o700); err != nil {
		t.Fatal(err)
	}
	installData := readFileString(t, filepath.Join("assets", "herdr", "install.sh"))
	installData = strings.ReplaceAll(installData, "/usr/local", localDir)
	if err := os.WriteFile(filepath.Join(featureDir, "install.sh"), []byte(installData), 0o755); err != nil {
		t.Fatal(err)
	}
	syncScript := readFileString(t, filepath.Join("assets", "herdr", "install-skill.sh"))
	if err := os.WriteFile(filepath.Join(featureDir, "install-skill.sh"), []byte(syncScript), 0o755); err != nil {
		t.Fatal(err)
	}
	postStartScript := readFileString(t, filepath.Join("assets", "herdr", "post-start.sh"))
	if err := os.WriteFile(filepath.Join(featureDir, "post-start.sh"), []byte(postStartScript), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("/bin/sh", filepath.Join(featureDir, "install.sh"))
	cmd.Dir = featureDir
	cmd.Env = []string{"PATH=" + bin, "_REMOTE_USER_HOME=" + remoteHome}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("install.sh failed: %v\n%s", err, output)
	}

	if _, err := os.Stat(filepath.Join(localDir, "bin", "herdr-core")); err != nil {
		t.Fatalf("missing installed herdr-core binary: %v", err)
	}
	if got := readFileString(t, filepath.Join(localDir, "share", "herdr-core", "skills", "herdr-core", "SKILL.md")); got != wantSkill {
		t.Fatalf("shared SKILL.md mismatch: got %q", got)
	}
	if info, err := os.Stat(filepath.Join(localDir, "share", "herdr-core", "install-skill.sh")); err != nil {
		t.Fatalf("missing installed install-skill.sh: %v", err)
	} else if info.Mode()&0o111 == 0 {
		t.Fatalf("install-skill.sh mode = %v, want executable", info.Mode())
	}
	if info, err := os.Stat(filepath.Join(localDir, "share", "herdr-core", "post-start.sh")); err != nil {
		t.Fatalf("missing installed post-start.sh: %v", err)
	} else if info.Mode()&0o111 == 0 {
		t.Fatalf("post-start.sh mode = %v, want executable", info.Mode())
	}
	if got := readFileString(t, filepath.Join(remoteHome, ".agents", "skills", "herdr-core", "SKILL.md")); got != wantSkill {
		t.Fatalf("remote user .agents SKILL.md mismatch: got %q", got)
	}
}

func TestHerdrInstallSkillScript(t *testing.T) {
	scriptPath, err := filepath.Abs(filepath.Join("assets", "herdr", "install-skill.sh"))
	if err != nil {
		t.Fatal(err)
	}
	wantSkill := "---\nname: herdr-core\ndescription: test\n---\nRun hc --skill.\n"
	skillSrc := filepath.Join(t.TempDir(), "SKILL.md")
	if err := os.WriteFile(skillSrc, []byte(wantSkill), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("bare home installs only agents skill", func(t *testing.T) {
		home := t.TempDir()
		emptyBin := t.TempDir()
		for _, name := range []string{"mkdir", "cp", "chmod", "cmp"} {
			if path, err := exec.LookPath(name); err == nil {
				_ = os.Symlink(path, filepath.Join(emptyBin, name))
			}
		}
		cmd := exec.Command("/bin/sh", scriptPath)
		cmd.Env = []string{"HOME=" + home, "PATH=" + emptyBin, "HERDR_SKILL_SRC=" + skillSrc}
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("install-skill.sh failed: %v\n%s", err, output)
		}
		if got := readFileString(t, filepath.Join(home, ".agents", "skills", "herdr-core", "SKILL.md")); got != wantSkill {
			t.Fatalf("agents SKILL.md mismatch: %q", got)
		}
		if _, err := os.Stat(filepath.Join(home, ".claude")); !os.IsNotExist(err) {
			t.Fatalf("expected .claude not to be created, err=%v", err)
		}
		if _, err := os.Stat(filepath.Join(home, ".gemini")); !os.IsNotExist(err) {
			t.Fatalf("expected .gemini not to be created, err=%v", err)
		}
	})

	t.Run("existing claude and gemini dirs receive skill", func(t *testing.T) {
		home := t.TempDir()
		if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0o700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("/bin/sh", scriptPath)
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "HERDR_SKILL_SRC=" + skillSrc}
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("install-skill.sh failed: %v\n%s", err, output)
		}
		for _, rel := range []string{
			filepath.Join(".agents", "skills", "herdr-core", "SKILL.md"),
			filepath.Join(".claude", "skills", "herdr-core", "SKILL.md"),
			filepath.Join(".gemini", "config", "skills", "herdr-core", "SKILL.md"),
		} {
			if got := readFileString(t, filepath.Join(home, rel)); got != wantSkill {
				t.Fatalf("%s mismatch: %q", rel, got)
			}
		}
	})

	t.Run("existing symlink is preserved", func(t *testing.T) {
		home := t.TempDir()
		custom := filepath.Join(home, "custom-skill.md")
		if err := os.WriteFile(custom, []byte("custom"), 0o600); err != nil {
			t.Fatal(err)
		}
		claudeSkillDir := filepath.Join(home, ".claude", "skills", "herdr-core")
		if err := os.MkdirAll(claudeSkillDir, 0o700); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(claudeSkillDir, "SKILL.md")
		if err := os.Symlink(custom, link); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("/bin/sh", scriptPath)
		cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "HERDR_SKILL_SRC=" + skillSrc}
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("install-skill.sh failed: %v\n%s", err, output)
		}
		if got := readFileString(t, custom); got != "custom" {
			t.Fatalf("symlink target was modified: %q", got)
		}
	})
}

func TestHerdrPostStartScript(t *testing.T) {
	scriptPath, err := filepath.Abs(filepath.Join("assets", "herdr", "post-start.sh"))
	if err != nil {
		t.Fatal(err)
	}
	wantSkill := "---\nname: herdr-core\ndescription: test\n---\nRun hc --skill.\n"
	skillSrc := filepath.Join(t.TempDir(), "SKILL.md")
	if err := os.WriteFile(skillSrc, []byte(wantSkill), 0o644); err != nil {
		t.Fatal(err)
	}

	makeFakeBin := func(t *testing.T, withBash bool) (string, string, string) {
		t.Helper()
		bin := t.TempDir()
		for _, name := range []string{"mkdir", "cp", "chmod", "cmp", "dirname", "sh"} {
			if path, err := exec.LookPath(name); err == nil {
				_ = os.Symlink(path, filepath.Join(bin, name))
			}
		}
		bashPath := ""
		if withBash {
			bashPath = filepath.Join(bin, "bash")
			if err := os.WriteFile(bashPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		recordFile := filepath.Join(t.TempDir(), "herdr-call.txt")
		fakeHerdr := "#!/bin/sh\n" +
			"printf 'ARGS=%s\\nSHELL=%s\\nAWS_CONTAINER_GET_CREDS_URI=%s\\n' \"$*\" \"${SHELL:-}\" \"${AWS_CONTAINER_GET_CREDS_URI:-}\" >> \"$RECORD_FILE\"\n"
		herdrPath := filepath.Join(bin, "herdr-core")
		if err := os.WriteFile(herdrPath, []byte(fakeHerdr), 0o755); err != nil {
			t.Fatal(err)
		}
		return bin, bashPath, recordFile
	}

	t.Run("stops existing server then starts with container env and prefers bash when SHELL is unset", func(t *testing.T) {
		home := t.TempDir()
		bin, bashPath, recordFile := makeFakeBin(t, true)
		cmd := exec.Command("/bin/sh", scriptPath)
		cmd.Env = []string{
			"HOME=" + home,
			"PATH=" + bin,
			"HERDR_SKILL_SRC=" + skillSrc,
			"RECORD_FILE=" + recordFile,
			"AWS_CONTAINER_GET_CREDS_URI=http://172.17.0.1:8001",
		}
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("post-start.sh failed: %v\n%s", err, output)
		}
		if got := readFileString(t, filepath.Join(home, ".agents", "skills", "herdr-core", "SKILL.md")); got != wantSkill {
			t.Fatalf("agents SKILL.md mismatch: %q", got)
		}
		got := readFileString(t, recordFile)
		want := "ARGS=server stop\nSHELL=\nAWS_CONTAINER_GET_CREDS_URI=http://172.17.0.1:8001\n" +
			"ARGS=server start\nSHELL=" + bashPath + "\nAWS_CONTAINER_GET_CREDS_URI=http://172.17.0.1:8001\n"
		if got != want {
			t.Fatalf("herdr-core invocation mismatch:\ngot:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("falls back to sh when bash is unavailable", func(t *testing.T) {
		home := t.TempDir()
		bin, _, recordFile := makeFakeBin(t, false)
		cmd := exec.Command("/bin/sh", scriptPath)
		cmd.Env = []string{
			"HOME=" + home,
			"PATH=" + bin,
			"HERDR_SKILL_SRC=" + skillSrc,
			"RECORD_FILE=" + recordFile,
			"AWS_CONTAINER_GET_CREDS_URI=http://172.17.0.1:8002",
		}
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("post-start.sh failed: %v\n%s", err, output)
		}
		got := readFileString(t, recordFile)
		want := "ARGS=server stop\nSHELL=\nAWS_CONTAINER_GET_CREDS_URI=http://172.17.0.1:8002\n" +
			"ARGS=server start\nSHELL=" + filepath.Join(bin, "sh") + "\nAWS_CONTAINER_GET_CREDS_URI=http://172.17.0.1:8002\n"
		if got != want {
			t.Fatalf("herdr-core invocation mismatch:\ngot:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("upgrades sh SHELL to bash when bash is available", func(t *testing.T) {
		home := t.TempDir()
		bin, bashPath, recordFile := makeFakeBin(t, true)
		cmd := exec.Command("/bin/sh", scriptPath)
		cmd.Env = []string{
			"HOME=" + home,
			"PATH=" + bin,
			"SHELL=/bin/sh",
			"HERDR_SKILL_SRC=" + skillSrc,
			"RECORD_FILE=" + recordFile,
		}
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("post-start.sh failed: %v\n%s", err, output)
		}
		got := readFileString(t, recordFile)
		if !strings.Contains(got, "ARGS=server start\nSHELL="+bashPath+"\n") {
			t.Fatalf("expected server start with SHELL=%s, got:\n%s", bashPath, got)
		}
	})

	t.Run("preserves custom executable SHELL", func(t *testing.T) {
		home := t.TempDir()
		bin, _, recordFile := makeFakeBin(t, true)
		customShell := filepath.Join(bin, "zsh")
		if err := os.WriteFile(customShell, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("/bin/sh", scriptPath)
		cmd.Env = []string{
			"HOME=" + home,
			"PATH=" + bin,
			"SHELL=" + customShell,
			"HERDR_SKILL_SRC=" + skillSrc,
			"RECORD_FILE=" + recordFile,
		}
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("post-start.sh failed: %v\n%s", err, output)
		}
		got := readFileString(t, recordFile)
		if !strings.Contains(got, "ARGS=server start\nSHELL="+customShell+"\n") {
			t.Fatalf("expected server start with SHELL=%s, got:\n%s", customShell, got)
		}
	})

	t.Run("continues to server start even when server stop fails", func(t *testing.T) {
		home := t.TempDir()
		bin, bashPath, recordFile := makeFakeBin(t, true)
		fakeHerdr := "#!/bin/sh\n" +
			"printf 'ARGS=%s\\nSHELL=%s\\n' \"$*\" \"${SHELL:-}\" >> \"$RECORD_FILE\"\n" +
			"if [ \"$1\" = \"server\" ] && [ \"$2\" = \"stop\" ]; then exit 1; fi\n"
		if err := os.WriteFile(filepath.Join(bin, "herdr-core"), []byte(fakeHerdr), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("/bin/sh", scriptPath)
		cmd.Env = []string{
			"HOME=" + home,
			"PATH=" + bin,
			"HERDR_SKILL_SRC=" + skillSrc,
			"RECORD_FILE=" + recordFile,
		}
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("post-start.sh failed: %v\n%s", err, output)
		}
		got := readFileString(t, recordFile)
		want := "ARGS=server stop\nSHELL=\nARGS=server start\nSHELL=" + bashPath + "\n"
		if got != want {
			t.Fatalf("herdr-core invocation mismatch:\ngot:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("ignores herdr-core server start errors", func(t *testing.T) {
		home := t.TempDir()
		bin, _, _ := makeFakeBin(t, true)
		if err := os.WriteFile(filepath.Join(bin, "herdr-core"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("/bin/sh", scriptPath)
		cmd.Env = []string{
			"HOME=" + home,
			"PATH=" + bin,
			"HERDR_SKILL_SRC=" + skillSrc,
		}
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("post-start.sh should not fail when herdr-core fails: %v\n%s", err, output)
		}
	})
}
