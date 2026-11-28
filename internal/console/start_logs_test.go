package console

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestStartLogWriterSummarizesChunkedOutput(t *testing.T) {
	var output bytes.Buffer
	writer := &startLogWriter{output: &output, seen: make(map[string]bool)}
	chunks := []string{
		"[2026-11-28T10:24:04.667Z] #20 2.074 (1/3) Installing libintl (1.0-r0)\n",
		"[2026-11-28T10:24:05.989Z] #20 3.396 ==> Instal",
		"ling Codex CLI\n#20 3.405 ==> Downloading Codex CLI\r42%\r100%\n",
		"#20 3.396 ==> Installing Codex CLI\n\x1b[32m#20 4.000 Feature: Git\x1b[0m\n",
		"Setting up curl (8.0)\n#20 DONE 24.3s\nInstalling final package",
	}
	for _, chunk := range chunks {
		if n, err := writer.Write([]byte(chunk)); n != len(chunk) || err != nil {
			t.Fatalf("Write = %d, %v", n, err)
		}
	}
	raw := writer.finish()
	want := "Installing libintl (1.0-r0)\nInstalling Codex CLI\nFeature: Git\nSetting up curl (8.0)\nInstalling final package\n"
	if output.String() != want {
		t.Fatalf("summary = %q, want %q", output.String(), want)
	}
	if raw != strings.Join(chunks, "") {
		t.Fatal("full log was not retained")
	}
}

func TestRunStartWithLogs(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "success"
		if fail {
			name = "failure"
		}
		t.Run(name, func(t *testing.T) { checkStartLogs(t, fail) })
	}
}

func checkStartLogs(t *testing.T, fail bool) {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	previousOutput, previousScreen := os.Stdout, screenActive
	os.Stdout, screenActive = file, false
	defer func() { os.Stdout, screenActive = previousOutput, previousScreen }()
	script := "printf 'Installing Codex CLI\\nDownloading 50%%\\n'; printf 'diagnostic detail\\n' >&2"
	if fail {
		script += "; exit 1"
	}
	cleaned := false
	err = runStartWithLogs(exec.Command("sh", "-c", script), "Start", "$ devcontainer up\n", func() { cleaned = true })
	if (err != nil) != fail || !cleaned {
		t.Fatalf("error = %v, cleaned = %v", err, cleaned)
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	checkStartLogOutput(t, string(output), fail)
}

func checkStartLogOutput(t *testing.T, output string, fail bool) {
	t.Helper()
	if !strings.Contains(output, "Installing Codex CLI") {
		t.Fatalf("missing installation summary: %s", output)
	}
	for _, detail := range []string{"Downloading 50%", "diagnostic detail"} {
		if strings.Contains(output, detail) != fail {
			t.Fatalf("unexpected visibility for %q: %s", detail, output)
		}
	}
	if strings.Contains(output, "Container started successfully.") == fail {
		t.Fatalf("unexpected completion status: %s", output)
	}
}
