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
	input := `[2026-11-28T10:55:45.398Z] #21 [target 6/6] RUN install feature
#20 [target 5/6] RUN echo ordinary
#20 0.120 ordinary command output
#20 0.121
#21 0.744 ===========================================================================
#21 0.744 Feature       : GitHub CLI with host pass
#21 0.744 Description   : Use a GitHub PAT stored in host pass.
#21 0.744 Id            : Unknown
#21 0.744 Version       : 1.0.1
#21 0.744 Documentation :
#21 0.744 Options       :
#21 0.744     PASSENTRY="dch/github/pat"
#21 0.744 ===========================================================================
#21 0.800 Get:1 http://example.test packages
#21 0.900 The following NEW packages will be installed:
#21 0.900   gh libexample
#21 0.901   another-package
#21 0.902 0 upgraded, 3 newly installed
#21 0.903 Selecting previously unselected package gh.
#21 0.904 Unpacking gh...
#21 DONE 1.0s
`
	var log compactBuildLog
	// Writes can split timestamps, headers, package names, and UTF-8 sequences.
	for offset := 0; offset < len(input); offset += 7 {
		log.Write([]byte(input[offset:min(offset+7, len(input))]))
	}
	log.Flush()
	output := log.String()
	requireLogContains(t, output, []string{
		"#21 [target 6/6] RUN install feature", "#20 [target 5/6] RUN echo ordinary",
		"====================== GitHub CLI with host pass", "Description   : Use a GitHub PAT",
		"Version       : 1.0.1", "Documentation :", "    PASSENTRY=", "Dependencies  :\n    - gh\n    - libexample\n    - another-package", "#21 DONE 1.0s",
	})
	requireLogOmits(t, output, []string{"ordinary command output", "Id ", "Get:1", "Unpacking", "newly installed", "[2026-", "#21 0."})
	if strings.Count(output, "    - gh\n") != 1 {
		t.Fatalf("duplicate dependency: %s", output)
	}
}

func TestCompactBuildLogInterleavedFeaturesAndErrors(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("#1 0.1 Feature : First\n#2 0.1 Feature : Second\n#1 0.2 ====\n#2 0.2 ====\n#1 0.3 (1/2) Installing curl (8.0)\n#2 0.3 Selecting previously unselected package git.\n#1 0.4 E: Unable to locate package missing\n#2 ERROR: installation failed\n#3 CACHED"))
	log.Flush()
	output := log.String()
	requireLogContains(t, output, []string{
		"First ======================\nFeature : First\nDependencies  :\n    - curl\n",
		"Second ======================\nFeature : Second\nDependencies  :\n    - git\n",
		"#1 E: Unable to locate package missing", "#2 ERROR: installation failed", "#3 CACHED",
	})
}

func TestCompactBuildLogRPMPackages(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("#1 0.1 Feature : GitHub CLI\n#1 0.2 ====\n#1 0.3 Installing:\n#1 0.3  gh x86_64 2.0 github-cli 10 M\n#1 0.3 Installing dependencies:\n#1 0.3  git x86_64 2.0 base 5 M\n#1 0.3 \n#1 0.4 Transaction Summary\n#1 0.4 Installing package progress chatter\n"))
	output := log.String()
	requireLogContains(t, output, []string{"Dependencies  :\n    - gh\n    - git\n"})
	requireLogOmits(t, output, []string{"Transaction Summary", "progress chatter"})
}

func TestCompactBuildLogSplitLineEndings(t *testing.T) {
	var log compactBuildLog
	for _, chunk := range []string{"#1 [stage 1/1] RUN test\r", "\n#1 0.1 hidden\r", "#1 DONE\r"} {
		log.Write([]byte(chunk))
	}
	log.Flush()
	if got, want := log.String(), "#1 [stage 1/1] RUN test\n#1 DONE\n"; got != want {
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
	requireLogContains(t, string(output), []string{"$ devcontainer up", "Initialize Feature configuration", "host requirements ready"})
	if strings.Count(string(output), "Initialize Feature configuration") != 1 {
		t.Fatalf("initialization shown more than once: %s", output)
	}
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
	if got, want := log.String(), "#1 [stage 1/1] RUN test\n#1 DONE\n"; got != want {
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
