package console

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
)

var startLogPrefix = regexp.MustCompile(`^(?:\[[^\]]+\]\s*)?(?:#\d+\s+(?:\d+(?:\.\d+)?\s+)?)?`)
var startInstallMessage = regexp.MustCompile(`^(?:==>\s*|\(\d+/\d+\)\s*)?(Installing\s+.+|Setting up\s+.+|Feature\s*:\s*.+)$`)

type startLogWriter struct {
	mu      sync.Mutex
	raw     strings.Builder
	pending string
	seen    map[string]bool
	output  io.Writer
}

func (w *startLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.raw.Write(p)
	w.pending += string(p)
	for {
		end := strings.IndexAny(w.pending, "\r\n")
		if end < 0 {
			break
		}
		w.summarize(w.pending[:end])
		w.pending = w.pending[end+1:]
	}
	return len(p), nil
}

func (w *startLogWriter) summarize(line string) {
	line = logANSISequence.ReplaceAllString(line, "")
	line = startLogPrefix.ReplaceAllString(strings.TrimSpace(line), "")
	match := startInstallMessage.FindStringSubmatch(strings.TrimSpace(line))
	if match == nil || w.seen[match[1]] {
		return
	}
	w.seen[match[1]] = true
	fmt.Fprintln(w.output, match[1])
}

func (w *startLogWriter) finish() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.summarize(w.pending)
	w.pending = ""
	return w.raw.String()
}

func runStartWithLogs(cmd *exec.Cmd, title, command string, cleanup func()) error {
	if cleanup != nil {
		defer cleanup()
	}
	var output io.Writer = os.Stdout
	var live *liveLogWriter
	if screenActive && terminalOutput() {
		rows, width, _ := terminalSize()
		live = &liveLogWriter{title: title, rows: rows, width: width}
		output = live
	}
	fmt.Fprint(output, command, "Starting container…\n")
	writer := &startLogWriter{output: output, seen: make(map[string]bool)}
	cmd.Stdout = writer
	cmd.Stderr = writer
	err := cmd.Run()
	raw := writer.finish()
	if err != nil {
		showLogs(title, []byte(command+raw+"\n"+err.Error()+"\n"))
		return err
	}
	fmt.Fprintln(output, "Container started successfully.")
	if live != nil {
		showLogs(title, []byte(live.String()))
	}
	return nil
}
