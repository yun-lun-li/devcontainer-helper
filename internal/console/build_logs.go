package console

import (
	"fmt"
	"regexp"
	"strings"
)

var buildLogTimestamp = regexp.MustCompile(`^\[[^\]]+\]\s*`)
var buildLogStep = regexp.MustCompile(`^(#\d+)\s+(?:(\d+(?:\.\d+)?)(?: |$))?(.*)$`)
var buildStage = regexp.MustCompile(`^(\[[^\]]+\])\s+(.*)$`)

type buildStepSummary struct {
	stage    string
	command  string
	status   string
	header   []string
	inHeader bool
}

type buildLogEntry struct {
	text   string
	step   *buildStepSummary
	hidden bool
}

type compactBuildLog struct {
	pending string
	entries []buildLogEntry
	steps   map[string]*buildStepSummary
	failed  bool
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
		if log.pending[end] == '\r' {
			rest = strings.TrimPrefix(rest, "\n")
		}
		log.pending = rest
		log.line(line)
	}
}

func (log *compactBuildLog) Flush() {
	if log.pending != "" {
		log.line(strings.TrimSuffix(log.pending, "\r"))
		log.pending = ""
	}
}

func (log *compactBuildLog) line(line string) {
	line = logANSISequence.ReplaceAllString(line, "")
	plain := buildLogTimestamp.ReplaceAllString(line, "")
	if strings.TrimSpace(plain) == "" {
		return
	}
	parts := buildLogStep.FindStringSubmatch(plain)
	if parts == nil {
		log.entries = append(log.entries, buildLogEntry{text: line})
		return
	}
	if log.steps == nil {
		log.steps = make(map[string]*buildStepSummary)
	}
	step := log.steps[parts[1]]
	if stage := buildStage.FindStringSubmatch(parts[3]); parts[2] == "" && stage != nil {
		step = &buildStepSummary{stage: stage[1], command: stage[2]}
		log.steps[parts[1]] = step
		log.entries = append(log.entries, buildLogEntry{step: step})
		return
	}
	log.stepOutput(step, parts[2], parts[3])
}

func (log *compactBuildLog) stepOutput(step *buildStepSummary, elapsed, text string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	if step != nil {
		if elapsed == "" && (strings.HasPrefix(trimmed, "DONE") || trimmed == "CACHED") {
			step.status = trimmed
			return
		}
		if elapsed != "" && step.consumeHeader(text) {
			return
		}
	}
	log.entries = append(log.entries, buildLogEntry{text: text, hidden: !isBuildError(trimmed)})
}

func (step *buildStepSummary) consumeHeader(text string) bool {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "Feature") && strings.Contains(trimmed, ":") {
		step.inHeader = true
		step.header = append(step.header, strings.Repeat("=", 75), text)
		return true
	}
	if !step.inHeader {
		return false
	}
	step.header = append(step.header, text)
	if strings.HasPrefix(trimmed, "====") {
		step.inHeader = false
	}
	return true
}

func isBuildError(text string) bool {
	lower := strings.ToLower(text)
	return strings.HasPrefix(lower, "error") || strings.Contains(lower, ": error") || strings.HasPrefix(lower, "e:") || strings.Contains(lower, "failed") || strings.Contains(lower, "not found")
}

func (log *compactBuildLog) String() string {
	var output strings.Builder
	for _, entry := range log.entries {
		if entry.hidden && !log.failed {
			continue
		}
		if entry.step == nil {
			fmt.Fprintln(&output, entry.text)
		} else {
			entry.step.render(&output)
		}
	}
	return output.String()
}

func (step *buildStepSummary) render(output *strings.Builder) {
	if len(step.header) > 0 {
		fmt.Fprintln(output, step.stage)
		for _, line := range step.header {
			fmt.Fprintln(output, line)
		}
		return
	}
	status := ""
	if step.status != "" {
		status = " (" + step.status + ")"
	}
	fmt.Fprintf(output, "%s%s %s\n", step.stage, status, step.command)
}
