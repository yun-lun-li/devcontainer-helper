package console

import (
	"bufio"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBuildTimersRunTogetherAndStopOnCompletion(t *testing.T) {
	var log compactBuildLog
	start := time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)
	log.Write([]byte("[2026-11-28T15:00:00Z] #1 [stage 1/1] RUN install\n" +
		"[2026-11-28T15:00:03Z] #1 0.1 Feature : Example\n#1 0.1 ====\n"))
	requireLogContains(t, log.stringAt(start.Add(7*time.Second)), []string{
		"Building devcontainer image and installing features… (7s) ⠋", "Installing feature: Example (4s) ⠋",
	})
	requireLogContains(t, log.stringAt(start.Add(7100*time.Millisecond)), []string{
		"Building devcontainer image and installing features… (7s) ⠙", "Installing feature: Example (4s) ⠙",
	})
	log.Write([]byte("[2026-11-28T15:00:10Z] #1 DONE 10s\n"))
	requireLogContains(t, log.stringAt(start.Add(12*time.Second)), []string{
		"Building devcontainer image and installing features… (12s) ⠋", "Installing feature: Example (7s)\n",
	})
	log.Write([]byte("[2026-11-28T15:00:19Z] #2 exporting to image\n[2026-11-28T15:00:20Z] #2 DONE 1s\n" +
		"[2026-11-28T15:00:21Z] Start: Run: docker run image\n"))
	requireLogContains(t, log.stringAt(start.Add(24*time.Second)), []string{
		"Building devcontainer image and installing features… (20s)\n",
		"Starting container and running postCreateCommand… (3s) ⠋",
	})
	log.Write([]byte("[2026-11-28T15:00:27Z] {\"outcome\":\"success\",\"remoteUser\":\"apie\",\"remoteWorkspaceFolder\":\"/workspace\"}\n"))
	requireLogContains(t, log.stringAt(start.Add(time.Hour)), []string{
		"Building devcontainer image and installing features… (20s)\n", "Installing feature: Example (7s)\n",
		"Starting container and running postCreateCommand… (6s)\n", "Ready in 27s · apie · /workspace",
	})
}

func TestBuildTimersFreezeWhenCommandExits(t *testing.T) {
	var log compactBuildLog
	start := time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)
	log.Write([]byte("[2026-11-28T15:00:00Z] #1 [stage 1/1] RUN install\n" +
		"[2026-11-28T15:00:03Z] #1 0.1 Feature : Example\n"))
	log.failed = true
	log.finish(start.Add(9 * time.Second))
	log.finish(start.Add(time.Hour))
	requireLogContains(t, log.stringAt(start.Add(2*time.Hour)), []string{
		"Building devcontainer image and installing features… (9s)\n", "Installing feature: Example (6s)\n",
	})
}

func TestBuildTimersRefreshWithoutNewOutput(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	original, active := os.Stdout, screenActive
	os.Stdout, screenActive = writer, true
	defer func() { os.Stdout, screenActive = original, active }()
	var log compactBuildLog
	log.Write([]byte("#1 [stage 1/1] RUN install\n"))
	live := &liveLogWriter{compact: &log, rows: 24, width: 100}
	refreshed := make(chan string, 1)
	go readTimerRefresh(reader, refreshed)
	stop := live.startRefresh()
	defer stop()
	select {
	case line := <-refreshed:
		if !strings.Contains(line, "s) ") {
			t.Errorf("missing ticking spinner: %s", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no redraw without new log output")
	}
}

func readTimerRefresh(reader io.Reader, refreshed chan<- string) {
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), "Building devcontainer image") {
			select {
			case refreshed <- scanner.Text():
			default:
			}
		}
	}
}
