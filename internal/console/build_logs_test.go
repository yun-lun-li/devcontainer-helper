package console

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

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
	if got := log.String(); strings.Contains(got, "\n\n") {
		t.Fatalf("log contains blank lines: %q", got)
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

func TestDevcontainerLogsDetachStandardInput(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "logs")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	original := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = original }()

	cmd := exec.Command("sh", "-c", "cat")
	cmd.Stdin = os.Stdin
	if err := runDevcontainerWithLogs(cmd, "up", "$ up\n", nil, nil); err != nil {
		t.Fatalf("runDevcontainerWithLogs failed: %v", err)
	}
	if cmd.Stdin != nil {
		t.Fatalf("cmd.Stdin was not detached: %v", cmd.Stdin)
	}
}
