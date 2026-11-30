package console

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

func TestLiveLogWriterFollowsLatestOutput(t *testing.T) {
	for _, width := range []int{40, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			checkLiveLogTail(t, width)
		})
	}
}

func checkLiveLogTail(t *testing.T, width int) {
	t.Helper()
	reader, file, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	original := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = original }()
	writer := &liveLogWriter{title: "Build", rows: 10, width: width}
	for i := 0; i < 12; i++ {
		if _, err := fmt.Fprintf(writer, "step %02d %s\n", i, strings.Repeat("x", 40)); err != nil {
			t.Fatal(err)
		}
	}
	file.Close()
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	frames := strings.Split(string(output), "╭")
	latest := frames[len(frames)-1]
	if !strings.Contains(latest, "step 11") {
		t.Fatalf("latest log missing from final frame: %s", latest)
	}
	if strings.Contains(latest, "step 00") {
		t.Fatalf("old log still visible in final frame: %s", latest)
	}
}

func TestWrappedLogLinesOmitsTrailingEmptyLine(t *testing.T) {
	for _, output := range []string{"ready", "ready\n", "ready\r\n"} {
		lines := wrappedLogLines(output, 80)
		if len(lines) != 1 || lines[0] != "ready" {
			t.Errorf("wrappedLogLines(%q) = %q, want [ready]", output, lines)
		}
	}
	if lines := wrappedLogLines("", 80); len(lines) != 0 {
		t.Errorf("empty output produced %d lines", len(lines))
	}
}

func TestWrappedLogLinesStripsNonCSITerminalControl(t *testing.T) {
	input := "\x1b]0;Installing...\x07\x1bc\x1b(Bhello\x08 \x1b]8;;https://example.com\x1b\\world\x1b]8;;\x1b\\\x0c\x00\n"
	lines := wrappedLogLines(input, 80)
	if len(lines) != 1 || lines[0] != "hello world" {
		t.Fatalf("wrappedLogLines() = %q, want [hello world]", lines)
	}
}

func TestRenderLogBoxUpdatesInPlaceWithoutFullScreenClear(t *testing.T) {
	reader, file, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	original, active := os.Stdout, screenActive
	os.Stdout, screenActive = file, true
	defer func() { os.Stdout, screenActive = original, active }()

	writer := &liveLogWriter{title: "devcontainer up", rows: 10, width: 60, compact: &compactBuildLog{}}
	_, _ = writer.Write([]byte("#1 [stage 1/1] RUN install\n"))
	// Hidden build line should not trigger a redundant redraw.
	_, _ = writer.Write([]byte("#1 0.1 hidden noise\n"))
	_, _ = writer.Write([]byte("postCreateCommand step 1\n"))
	file.Close()

	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	rendered := string(output)
	if strings.Contains(rendered, "\x1b[2J") {
		t.Fatalf("renderLogBox emitted full-screen clear sequence: %q", rendered)
	}
	if !strings.Contains(rendered, "\x1b[H") {
		t.Fatalf("renderLogBox missing cursor-home sequence: %q", rendered)
	}
	if count := strings.Count(rendered, "\x1b[H"); count != 2 {
		t.Fatalf("expected 2 renders (skipping hidden line), got %d", count)
	}
	if !strings.Contains(rendered, "postCreateCommand step 1") {
		t.Fatalf("final render missing postCreateCommand output: %q", rendered)
	}
}

func TestRenderStyledLogBoxColorsRunningWhiteAndDoneGray(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("[2026-11-28T15:00:00Z] #1 [stage 1/1] RUN install\n" +
		"[2026-11-28T15:00:01Z] #1 0.1 Feature : DoneFeature\n#1 0.1 ====\n" +
		"[2026-11-28T15:00:03Z] #1 DONE 2.0s\n" +
		"[2026-11-28T15:00:04Z] #2 [stage 2/2] RUN install2\n" +
		"[2026-11-28T15:00:04Z] #2 0.1 Feature : RunningFeature\n#2 0.1 ====\n"))

	reader, file, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	original := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = original }()

	renderStyledLogBox("devcontainer up", log.StyledLines(), 0, true, true, 12, 90)
	file.Close()

	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	rendered := string(output)
	if !strings.Contains(rendered, "\x1b[90m[2026-11-28T15:00:01.000Z] Installing feature: DoneFeature (2s)") {
		t.Fatalf("finished feature should render in gray:\n%q", rendered)
	}
	if !strings.Contains(rendered, "\x1b[97m[2026-11-28T15:00:04.000Z] Installing feature: RunningFeature") {
		t.Fatalf("running feature should render in white:\n%q", rendered)
	}
}
