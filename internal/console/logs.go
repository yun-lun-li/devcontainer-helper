package console

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

var logANSISequence = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[PX^_][^\x1b]*\x1b\\|\x1b[\(\)\*\+\-\.\/][0-?@-~]|\x1b[@-Z\\-_0-9=><c]`)

func stripTerminalControl(s string) string {
	cleaned := logANSISequence.ReplaceAllString(s, "")
	var b strings.Builder
	b.Grow(len(cleaned))
	for _, r := range cleaned {
		if (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

type logBuffer struct {
	buffer bytes.Buffer
	mu     sync.Mutex
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *logBuffer) Bytes() []byte {
	return b.buffer.Bytes()
}

type liveLogWriter struct {
	mu           sync.Mutex
	title        string
	text         strings.Builder
	rows         int
	width        int
	compact      *compactBuildLog
	raw          *logBuffer
	rendered     bool
	lastRendered string
}

func (w *liveLogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.raw != nil {
		if n, err := w.raw.Write(p); err != nil {
			return n, err
		}
	}
	if w.compact != nil {
		w.compact.Write(p)
	} else {
		_, _ = w.text.Write(p)
	}
	if screenActive || w.compact == nil {
		w.renderLocked()
	}
	return len(p), nil
}

func (w *liveLogWriter) renderLocked() {
	lines := w.styledLines()
	signature := styledLinesSignature(lines)
	if w.rendered && signature == w.lastRendered {
		return
	}
	w.rendered = true
	w.lastRendered = signature
	renderStyledLogBox(w.title, lines, 0, true, menuColorEnabled(), w.rows, w.width)
}

func (w *liveLogWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.output()
}

func (w *liveLogWriter) StyledLines() []styledLogLine {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.styledLines()
}

func (w *liveLogWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.compact != nil {
		w.compact.Flush()
	}
}

func (w *liveLogWriter) output() string {
	if w.compact != nil {
		return w.compact.String()
	}
	return w.text.String()
}

func (w *liveLogWriter) styledLines() []styledLogLine {
	if w.compact != nil {
		return w.compact.StyledLines()
	}
	return plainStyledLines(w.text.String())
}

func plainStyledLines(output string) []styledLogLine {
	plain := stripTerminalControl(output)
	plain = strings.ReplaceAll(plain, "\r\n", "\n")
	plain = strings.ReplaceAll(plain, "\r", "\n")
	plain = strings.TrimRight(plain, "\n")
	if plain == "" {
		return nil
	}
	parts := strings.Split(plain, "\n")
	lines := make([]styledLogLine, len(parts))
	for i, part := range parts {
		lines[i] = styledLogLine{text: part}
	}
	return lines
}

func styledLinesSignature(lines []styledLogLine) string {
	var b strings.Builder
	for _, line := range lines {
		b.WriteByte(byte('0' + line.style))
		b.WriteString(line.text)
		b.WriteByte('\n')
	}
	return b.String()
}

// runDevcontainerWithLogs streams build output into a bounded, bordered viewport.
func runDevcontainerWithLogs(cmd *exec.Cmd, title, command string, onExit func(), before func(io.Writer) error) error {
	return runDevcontainerWithHooks(cmd, title, command, onExit, before, nil)
}

func runDevcontainerWithHooks(cmd *exec.Cmd, title, command string, onExit func(), before func(io.Writer) error, after func([]byte, io.Writer) error) error {
	if onExit != nil {
		defer onExit()
	}
	rows, width, _ := terminalSize()
	writer := &liveLogWriter{title: title, rows: rows, width: width, compact: &compactBuildLog{deferReady: after != nil}, raw: &logBuffer{}}
	_, _ = fmt.Fprint(writer, command)
	stopRefresh := writer.startRefresh()
	err := runLoggedCommand(cmd, writer, nil, before)
	writer.Flush()
	if err == nil && after != nil {
		err = after(writer.raw.Bytes(), writer)
		writer.Flush()
	}
	stopRefresh()
	now := time.Now().UTC()
	if err == nil {
		writer.compact.flushReady(now)
	}
	writer.compact.finish(now)
	if err != nil {
		writer.compact.failed = true
		_, _ = fmt.Fprintf(writer, "Error: %v\n", err)
		if title == "up" || title == "devcontainer up" {
			path, saveErr := saveFailedStartLog(writer.raw.Bytes())
			err = errors.Join(err, saveErr)
			if path != "" {
				_, _ = fmt.Fprintf(writer, "\nFull log: %s\n", path)
				err = fmt.Errorf("%w (full log: %s)", err, path)
			}
		}
	}
	showStyledLogs(title, writer.StyledLines(), []byte(writer.String()))
	return err
}

func saveFailedStartLog(output []byte) (string, error) {
	file, err := os.CreateTemp("", "dch-devcontainer-*.log")
	if err != nil {
		return "", fmt.Errorf("create devcontainer log: %w", err)
	}
	_, writeErr := file.Write(output)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return "", fmt.Errorf("write devcontainer log: %w", err)
	}
	return file.Name(), nil
}

func runLoggedCommand(cmd *exec.Cmd, writer *liveLogWriter, onExit func(), before func(io.Writer) error) error {
	if onExit != nil {
		defer onExit()
	}
	if before != nil {
		var initialization logBuffer
		if err := before(&initialization); err != nil {
			_, _ = writer.Write(initialization.Bytes())
			writer.Flush()
			return err
		}
		if writer.raw != nil {
			_, _ = writer.raw.Write(initialization.Bytes())
		}
	}
	if cmd.Stdin == os.Stdin {
		cmd.Stdin = nil
	}
	cmd.Stdout = writer
	cmd.Stderr = writer
	return cmd.Run()
}

// showLogs keeps the application bar fixed and scrolls only the bordered log box.
func showLogs(title string, output []byte) {
	showStyledLogs(title, plainStyledLines(string(output)), output)
}

func showStyledLogs(title string, styled []styledLogLine, plain []byte) {
	if !screenActive || !terminalInput() || !terminalOutput() {
		fmt.Print(string(plain))
		return
	}
	original, err := runStty("-g")
	if err != nil {
		fmt.Print(string(plain))
		return
	}
	if _, err := runStty("-echo", "-icanon", "min", "1", "time", "0"); err != nil {
		fmt.Print(string(plain))
		return
	}
	defer runStty(strings.TrimSpace(string(original)))

	rows, width, _ := terminalSize()
	pageSize := rows - 6
	if pageSize < 1 {
		pageSize = 1
	}
	lines := wrapStyledLogLines(styled, width)
	start := len(lines) - pageSize
	if start < 0 {
		start = 0
	}
	render := func() { renderStyledLogBox(title, styled, start, false, menuColorEnabled(), rows, width) }
	render()
	for {
		b, err := readTTYByte(inputTTYReader{}, 0, nil)
		if err != nil {
			return
		}
		changed := true
		switch b {
		case '\r', '\n', 'q', 'Q':
			return
		case 'k':
			if start > 0 {
				start--
			} else {
				changed = false
			}
		case 'j':
			if start+pageSize < len(lines) {
				start++
			} else {
				changed = false
			}
		case 'g':
			start = 0
		case 'G':
			start = max(0, len(lines)-pageSize)
		case 27:
			next, err := readTTYByte(inputTTYReader{}, 200*time.Millisecond, nil)
			if err != nil || next != '[' {
				changed = false
				break
			}
			dir, err := readTTYByte(inputTTYReader{}, 200*time.Millisecond, nil)
			if err != nil {
				changed = false
				break
			}
			switch dir {
			case 'A':
				if start > 0 {
					start--
				} else {
					changed = false
				}
			case 'B':
				if start+pageSize < len(lines) {
					start++
				} else {
					changed = false
				}
			case '5':
				_, _ = readTTYByte(inputTTYReader{}, 200*time.Millisecond, nil)
				start = max(0, start-pageSize)
			case '6':
				_, _ = readTTYByte(inputTTYReader{}, 200*time.Millisecond, nil)
				start = min(max(0, len(lines)-pageSize), start+pageSize)
			case 'H':
				start = 0
			case 'F':
				start = max(0, len(lines)-pageSize)
			default:
				changed = false
			}
		default:
			changed = false
		}
		if changed {
			render()
		}
	}
}

func renderLogBox(title, output string, start int, running bool, rows, width int) {
	renderStyledLogBox(title, plainStyledLines(output), start, running, menuColorEnabled(), rows, width)
}

func renderStyledLogBox(title string, rawLines []styledLogLine, start int, running, color bool, rows, width int) {
	if rows < 8 {
		rows = 8
	}
	if width < 30 {
		width = 30
	}
	innerWidth := width - 6
	pageSize := rows - 6
	if pageSize < 1 {
		pageSize = 1
	}
	lines := wrapStyledLogLines(rawLines, width)
	if running || start+pageSize > len(lines) {
		start = max(0, len(lines)-pageSize)
	}
	var frame strings.Builder
	lineEnd := "\n"
	if screenActive {
		frame.WriteString("\x1b[H")
		lineEnd = "\x1b[K\n"
	}
	frame.WriteString(dchHeaderLine(title, width))
	frame.WriteString(lineEnd)
	fmt.Fprintf(&frame, "  ╭%s╮%s", strings.Repeat("─", width-4), lineEnd)
	for i := 0; i < pageSize; i++ {
		var line styledLogLine
		if start+i < len(lines) {
			line = lines[start+i]
		}
		padded := fmt.Sprintf("%-*s", innerWidth, line.text)
		fmt.Fprintf(&frame, "  │ %s │%s", styleLogText(padded, line.style, color), lineEnd)
	}
	fmt.Fprintf(&frame, "  ╰%s╯%s", strings.Repeat("─", width-4), lineEnd)
	if running {
		frame.WriteString("  Build running…")
	} else {
		frame.WriteString("  ↑/↓ scroll  PgUp/PgDn page  Home/End jump  Enter return")
	}
	if screenActive {
		frame.WriteString("\x1b[K\x1b[J")
	}
	_, _ = fmt.Fprint(os.Stdout, frame.String())
}

func styleLogText(text string, style logLineStyle, color bool) string {
	if !color {
		return text
	}
	switch style {
	case logStyleRunning:
		return "\x1b[97m" + text + "\x1b[0m"
	case logStyleDone:
		return "\x1b[90m" + text + "\x1b[0m"
	default:
		return text
	}
}

func wrappedLogLines(output string, width int) []string {
	wrapped := wrapStyledLogLines(plainStyledLines(output), width)
	if len(wrapped) == 0 {
		return nil
	}
	lines := make([]string, len(wrapped))
	for i, line := range wrapped {
		lines[i] = line.text
	}
	return lines
}

func wrapStyledLogLines(lines []styledLogLine, width int) []styledLogLine {
	if len(lines) == 0 {
		return nil
	}
	inner := width - 6
	if inner < 20 {
		inner = 20
	}
	wrapped := make([]styledLogLine, 0, len(lines))
	for _, entry := range lines {
		text := stripTerminalControl(entry.text)
		text = strings.ReplaceAll(text, "\r\n", "\n")
		text = strings.ReplaceAll(text, "\r", "\n")
		for _, part := range strings.Split(text, "\n") {
			part = strings.ReplaceAll(part, "\t", "    ")
			runes := []rune(part)
			if len(runes) == 0 {
				wrapped = append(wrapped, styledLogLine{style: entry.style})
			}
			for len(runes) > 0 {
				n := min(inner, len(runes))
				wrapped = append(wrapped, styledLogLine{text: string(runes[:n]), style: entry.style})
				runes = runes[n:]
			}
		}
	}
	return wrapped
}

func terminalSize() (rows, columns int, err error) {
	rows, columns = 24, 80
	if size, e := runStty("size"); e == nil {
		if _, e = fmt.Sscan(string(size), &rows, &columns); e == nil && rows > 0 && columns > 0 {
			return rows, columns, nil
		}
	}
	return rows, columns, fmt.Errorf("terminal size unavailable")
}

type inputTTYReader struct{}

func (inputTTYReader) Read(p []byte) (int, error) { return os.Stdin.Read(p) }
