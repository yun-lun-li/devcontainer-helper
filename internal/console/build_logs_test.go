package console

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestCompactBuildLogStagesAndFeatureSummary(t *testing.T) {
	input := "[2026-11-28T14:36:43.143Z] @devcontainers/cli 0.89.0\n" +
		"#0 building with default instance\n#1 [internal] load metadata\n#1 DONE 0.0s\n" +
		"#5 [base 1/5] FROM golang\n#5 DONE 0.0s\n#10 [target 2/6] COPY features\n#10 CACHED\n" +
		"#20 [target 5/6] RUN install\n#20 0.231 ====\n#20 0.231 Feature       : OpenAI Codex CLI\n" +
		"#20 0.231 Id            : Unknown\n#20 0.231 Options       :\n#20 0.231     CODEXVERSION=\"latest\"\n#20 0.231 ====\n" +
		"#20 1.525 (1/3) Installing libintl\n#20 DONE 17.2s\n"
	var log compactBuildLog
	// Writes can split timestamps, headers, and line endings.
	for offset := 0; offset < len(input); offset += 7 {
		log.Write([]byte(input[offset:min(offset+7, len(input))]))
	}
	log.Flush()
	output := log.String()
	requireLogContains(t, output, []string{
		"[2026-11-28T14:36:43.143Z] @devcontainers/cli 0.89.0",
		"[base 1/5] (DONE 0.0s) FROM golang", "[target 2/6] (CACHED) COPY features",
		"[target 5/6]\n===========================================================================\nFeature       : OpenAI Codex CLI\nId            : Unknown\nOptions       :\n    CODEXVERSION=\"latest\"\n====",
	})
	requireLogOmits(t, output, []string{"#0", "#1", "#20", "Installing libintl", "RUN install", "Dependencies"})
}

func TestCompactBuildLogInterleavedFeaturesAndErrors(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("#1 [target 1/2] RUN first\n#2 [target 2/2] RUN second\n#1 0.1 Feature : First\n#2 0.1 Feature : Second\n#1 0.2 ====\n#2 0.2 ====\n#1 0.3 hidden\n#1 0.4 E: Unable to locate package\n#2 ERROR: installation failed\n"))
	output := log.String()
	requireLogContains(t, output, []string{"[target 1/2]\n", "Feature : First\n====", "[target 2/2]\n", "Feature : Second\n====", "E: Unable to locate package", "ERROR: installation failed"})
	requireLogOmits(t, output, []string{"hidden", "#1", "#2"})
	log.failed = true
	requireLogContains(t, log.String(), []string{"hidden"})
}

func TestCompactBuildLogSplitLineEndings(t *testing.T) {
	var log compactBuildLog
	for _, chunk := range []string{"#1 [stage 1/1] RUN test\r", "\n#1 0.1 hidden\r", "#1 DONE\r"} {
		log.Write([]byte(chunk))
	}
	log.Flush()
	if got, want := log.String(), "[stage 1/1] (DONE) RUN test\n"; got != want {
		t.Fatalf("log = %q, want %q", got, want)
	}
}

func TestDevcontainerLogsCombineInitializationAndUp(t *testing.T) {
	project := installFeatureProject(t, "printf 'host requirements ready\\n'")
	original := os.Stdout
	file, err := os.CreateTemp(t.TempDir(), "logs")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	os.Stdout = file
	defer func() { os.Stdout = original }()
	err = invokeProjectDevcontainer(project, "up", "--workspace-folder", project.Path)
	os.Stdout = original
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	requireLogContains(t, string(output), []string{"$ devcontainer up"})
	requireLogOmits(t, string(output), []string{"Initialize Feature configuration", "host requirements ready", "Full log:"})
}

func TestDevcontainerLogsShowInitializationFailure(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "logs")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	original := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = original }()
	before := func(output io.Writer) error {
		fmt.Fprint(output, "hook diagnostic without newline")
		return fmt.Errorf("hook failed")
	}
	err = runDevcontainerWithLogs(exec.Command("sh", "-c", "echo should-not-run"), "up", "$ up\n", nil, before)
	os.Stdout = original
	if err == nil {
		t.Fatal("initialization failure was ignored")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	requireLogContains(t, string(output), []string{"hook diagnostic without newline", "Error: hook failed"})
	requireLogOmits(t, string(output), []string{"should-not-run"})
}

func requireLogContains(t *testing.T, output string, values []string) {
	t.Helper()
	for _, value := range values {
		if !strings.Contains(output, value) {
			t.Errorf("log missing %q:\n%s", value, output)
		}
	}
}

func requireLogOmits(t *testing.T, output string, values []string) {
	t.Helper()
	for _, value := range values {
		if strings.Contains(output, value) {
			t.Errorf("log includes %q:\n%s", value, output)
		}
	}
}

func TestCompactBuildLogOmitsBlankLines(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("\n \t\n\x1b[0m\n[2026-11-28T10:55:45Z] \n#1 [stage 1/1] RUN test\n\n#1 0.1 \n#1 DONE\n"))
	log.Flush()
	if got, want := log.String(), "[stage 1/1] (DONE) RUN test\n"; got != want {
		t.Fatalf("log = %q, want %q", got, want)
	}
}

func TestDevcontainerLogsShowCommandFailure(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "logs")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	original := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = original }()
	cmd := exec.Command("sh", "-c", "printf '#1 0.1 permission denied\\n' >&2; exit 7")
	err = runDevcontainerWithLogs(cmd, "up", "$ up\n", nil, nil)
	os.Stdout = original
	if err == nil {
		t.Fatal("command failure was ignored")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	requireLogContains(t, string(output), []string{"permission denied", "exit status 7"})
}
