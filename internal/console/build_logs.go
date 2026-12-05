package console

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

var buildLogTimestamp = regexp.MustCompile(`^\[[^\]]+\]\s*`)
var buildLogStep = regexp.MustCompile(`^(#\d+)\s+(?:(\d+(?:\.\d+)?)(?: |$))?(.*)$`)
var buildStage = regexp.MustCompile(`^(\[[^\]]+\])\s+(.*)$`)
var buildDependency = regexp.MustCompile(`^(?:\(\d+/\d+\) Installing |Unpacking |Setting up )(.+)$`)

type buildStepSummary struct {
	stage        string
	command      string
	status       string
	timestamp    time.Time
	name         string
	header       []string
	dependencies []string
	inHeader     bool
	timer        buildLogTimer
}

type logLineStyle uint8

const (
	logStyleDefault logLineStyle = iota
	logStyleRunning
	logStyleDone
)

type styledLogLine struct {
	text  string
	style logLineStyle
}

type buildLogEntry struct {
	text      string
	step      *buildStepSummary
	hidden    bool
	timer     *buildLogTimer
	phase     *buildLogTimer
	done      bool
	important bool
}

type pendingReadyEvent struct {
	timestamp             time.Time
	remoteUser            string
	remoteWorkspaceFolder string
}

type compactBuildLog struct {
	pending          string
	entries          []buildLogEntry
	steps            map[string]*buildStepSummary
	failed           bool
	finished         bool
	deferReady       bool
	pendingReady     *pendingReadyEvent
	lastEventTime    time.Time
	started          time.Time
	operationStarted time.Time
	buildTimer       *buildLogTimer
	containerTimer   *buildLogTimer
	crActive         bool
	crStep           *buildStepSummary
	crElapsed        string
	crTimestamp      time.Time
}

func (log *compactBuildLog) Write(data []byte) {
	log.pending += string(data)
	for {
		end := strings.IndexAny(log.pending, "\r\n")
		if end < 0 {
			return
		}
		if log.pending[end] == '\r' && end == len(log.pending)-1 {
			return
		}
		line := log.pending[:end]
		rest := log.pending[end+1:]
		carriageReturn := log.pending[end] == '\r'
		if carriageReturn && strings.HasPrefix(rest, "\n") {
			rest = rest[1:]
			carriageReturn = false
		}
		log.pending = rest
		log.line(line, carriageReturn)
	}
}

func (log *compactBuildLog) Flush() {
	if log.pending != "" {
		log.line(strings.TrimSuffix(log.pending, "\r"), false)
		log.pending = ""
	}
	log.crActive = false
	log.crStep = nil
}

func buildLineTime(line string) time.Time {
	prefix := buildLogTimestamp.FindString(line)
	timestamp, err := time.Parse(time.RFC3339Nano, strings.Trim(strings.TrimSpace(prefix), "[]"))
	if err != nil {
		return time.Now().UTC()
	}
	return timestamp
}

func (log *compactBuildLog) event(timestamp time.Time, message string) {
	log.lastEventTime = timestamp
	log.entries = append(log.entries, buildLogEntry{text: fmt.Sprintf("[%s] %s", timestamp.Format("2006-01-02T15:04:05.000Z"), message)})
}

func (log *compactBuildLog) line(line string, carriageReturn bool) {
	line = stripTerminalControl(line)
	plain := buildLogTimestamp.ReplaceAllString(line, "")
	if strings.TrimSpace(plain) == "" {
		if !carriageReturn {
			log.crActive = false
			log.crStep = nil
		}
		return
	}
	timestamp := buildLineTime(line)
	if log.operationStarted.IsZero() && buildLogTimestamp.MatchString(line) {
		log.operationStarted = timestamp
	}
	parts := buildLogStep.FindStringSubmatch(plain)
	if parts == nil {
		if log.crActive {
			log.stepOutput(log.crStep, log.crElapsed, plain, log.crTimestamp)
			if !carriageReturn {
				log.crActive = false
				log.crStep = nil
			}
			return
		}
		log.devcontainerLine(line, plain)
		return
	}
	if log.started.IsZero() {
		log.started = timestamp
		log.buildTimer = log.timedEvent(timestamp, "Building devcontainer image and installing features…")
	}
	if log.steps == nil {
		log.steps = make(map[string]*buildStepSummary)
	}
	step := log.steps[parts[1]]
	if parts[2] == "" && isBuildStepStart(parts[3]) {
		step = newBuildStep(parts[3], timestamp)
		log.steps[parts[1]] = step
		log.entries = append(log.entries, buildLogEntry{step: step})
		log.crActive = false
		log.crStep = nil
		return
	}
	if carriageReturn {
		log.crActive = true
		log.crStep = step
		log.crElapsed = parts[2]
		log.crTimestamp = timestamp
	} else {
		log.crActive = false
		log.crStep = nil
	}
	log.stepOutput(step, parts[2], parts[3], timestamp)
}

func isBuildStepStart(text string) bool {
	return buildStage.MatchString(text) || strings.HasPrefix(text, "exporting to ")
}

func newBuildStep(text string, timestamp time.Time) *buildStepSummary {
	step := &buildStepSummary{command: text, timestamp: timestamp}
	if stage := buildStage.FindStringSubmatch(text); stage != nil {
		step.stage, step.command = stage[1], stage[2]
	}
	return step
}

func (log *compactBuildLog) stepOutput(step *buildStepSummary, elapsed, text string, timestamp time.Time) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	if step != nil {
		if elapsed == "" && (strings.HasPrefix(trimmed, "DONE") || trimmed == "CACHED") {
			step.status = trimmed
			step.timer.stop(timestamp)
			if strings.HasPrefix(step.command, "exporting to ") && strings.HasPrefix(trimmed, "DONE") {
				log.buildTimer.stop(timestamp)
				log.event(timestamp, fmt.Sprintf("Image built (%s)", timestamp.Sub(log.started).Round(time.Second)))
				log.entries[len(log.entries)-1].done = true
			}
			return
		}
		if elapsed != "" && step.consumeHeader(text, timestamp) {
			return
		}
		step.consumeDependency(trimmed)
	}
	isErr := isBuildError(trimmed)
	log.entries = append(log.entries, buildLogEntry{text: text, hidden: !isErr, important: isErr})
}

func (step *buildStepSummary) consumeHeader(text string, timestamp time.Time) bool {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "Feature") && strings.Contains(trimmed, ":") {
		_, name, _ := strings.Cut(trimmed, ":")
		step.name = strings.TrimSpace(name)
		step.timestamp = timestamp
		step.timer = buildLogTimer{started: timestamp}
		step.inHeader = true
		return true
	}
	if !step.inHeader {
		return false
	}
	if strings.HasPrefix(trimmed, "====") {
		step.inHeader = false
		return true
	}
	if !strings.HasPrefix(trimmed, "Id ") && !strings.HasPrefix(trimmed, "Id:") {
		step.header = append(step.header, text)
	}
	return true
}

func (step *buildStepSummary) consumeDependency(text string) {
	if step.name == "" {
		return
	}
	if match := buildDependency.FindStringSubmatch(text); match != nil {
		for _, dependency := range step.dependencies {
			if dependency == match[1] {
				return
			}
		}
		step.dependencies = append(step.dependencies, match[1])
	}
}

func isBuildError(text string) bool {
	lower := strings.ToLower(text)
	return lower == "error" || strings.HasPrefix(lower, "error:") || strings.HasPrefix(lower, "error ") || strings.Contains(lower, ": error") || strings.HasPrefix(lower, "e:") || strings.Contains(lower, "failed") || strings.Contains(lower, "not found")
}

func (log *compactBuildLog) String() string {
	return log.stringAt(time.Now())
}

func (log *compactBuildLog) StyledLines() []styledLogLine {
	return log.styledLinesAt(time.Now())
}

func (log *compactBuildLog) stringAt(now time.Time) string {
	lines := log.styledLinesAt(now)
	var output strings.Builder
	for _, line := range lines {
		fmt.Fprintln(&output, line.text)
	}
	return output.String()
}

func (log *compactBuildLog) styledLinesAt(now time.Time) []styledLogLine {
	lines := make([]styledLogLine, 0, len(log.entries))
	for _, entry := range log.entries {
		if entry.hidden && !log.failed {
			continue
		}
		if entry.step == nil {
			lines = append(lines, styledLogLine{
				text:  entry.text + entry.timer.suffix(now),
				style: log.entryStyle(entry),
			})
		} else {
			lines = append(lines, entry.step.renderLines(log.failed, now)...)
		}
	}
	return lines
}

func (log *compactBuildLog) entryStyle(entry buildLogEntry) logLineStyle {
	if entry.important {
		return logStyleRunning
	}
	if entry.done {
		return logStyleDone
	}
	if entry.timer != nil {
		if entry.timer.running() {
			return logStyleRunning
		}
		return logStyleDone
	}
	if entry.phase != nil {
		if entry.phase.running() {
			return logStyleRunning
		}
		return logStyleDone
	}
	if !log.finished && log.started.IsZero() && log.containerTimer == nil {
		return logStyleRunning
	}
	return logStyleDone
}

func (step *buildStepSummary) renderLines(failed bool, now time.Time) []styledLogLine {
	style := logStyleDone
	if step.timer.running() {
		style = logStyleRunning
	}
	if step.name != "" {
		lines := make([]styledLogLine, 0, 2+len(step.header)+len(step.dependencies))
		lines = append(lines, styledLogLine{
			text:  fmt.Sprintf("[%s] Installing feature: %s%s", step.timestamp.Format("2006-01-02T15:04:05.000Z"), step.name, step.timer.suffix(now)),
			style: style,
		})
		for _, line := range step.header {
			lines = append(lines, styledLogLine{text: "  | " + line, style: style})
		}
		if len(step.dependencies) > 0 {
			lines = append(lines, styledLogLine{text: "  | Dependencies  :", style: style})
			for _, dependency := range step.dependencies {
				lines = append(lines, styledLogLine{text: "  |   - " + dependency, style: style})
			}
		}
		return lines
	}
	if failed {
		return []styledLogLine{{
			text:  fmt.Sprintf("%s (%s) %s", step.stage, step.status, step.command),
			style: logStyleDone,
		}}
	}
	return nil
}
