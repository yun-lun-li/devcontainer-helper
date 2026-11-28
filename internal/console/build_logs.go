package console

import (
	"fmt"
	"regexp"
	"strings"
)

var buildLogTimestamp = regexp.MustCompile(`^\[[^\]]+\]\s*`)
var buildLogStep = regexp.MustCompile(`^(#\d+)\s+(?:(\d+(?:\.\d+)?)(?: |$))?(.*)$`)
var apkInstall = regexp.MustCompile(`^\(\d+/\d+\) Installing (\S+)`)

type featureLogSummary struct {
	fields             []string
	name               string
	dependencies       []string
	collectingPackages bool
	packageTable       bool
	inHeader           bool
}

type buildLogEntry struct {
	text    string
	feature *featureLogSummary
	hidden  bool
}

type compactBuildLog struct {
	pending string
	entries []buildLogEntry
	steps   map[string]*featureLogSummary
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
	line = buildLogTimestamp.ReplaceAllString(logANSISequence.ReplaceAllString(line, ""), "")
	if strings.TrimSpace(line) == "" {
		return
	}
	parts := buildLogStep.FindStringSubmatch(line)
	if parts == nil {
		log.entries = append(log.entries, buildLogEntry{text: line})
		return
	}
	if parts[2] == "" {
		log.entries = append(log.entries, buildLogEntry{text: line})
		return
	}
	log.buildOutput(parts[1], parts[3])
}

func (log *compactBuildLog) buildOutput(step, text string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	if strings.HasPrefix(trimmed, "Feature") && strings.Contains(trimmed, ":") {
		if log.steps == nil {
			log.steps = make(map[string]*featureLogSummary)
		}
		summary := &featureLogSummary{name: strings.TrimSpace(strings.SplitN(trimmed, ":", 2)[1]), inHeader: true}
		summary.fields = append(summary.fields, trimmed)
		log.steps[step] = summary
		log.entries = append(log.entries, buildLogEntry{feature: summary})
		return
	}
	if summary := log.steps[step]; summary != nil {
		summary.consume(text)
	}
	log.entries = append(log.entries, buildLogEntry{text: step + " " + trimmed, hidden: !isBuildError(trimmed)})
}

func isBuildError(text string) bool {
	lower := strings.ToLower(text)
	return strings.HasPrefix(lower, "error") || strings.Contains(lower, ": error") || strings.HasPrefix(lower, "e:") || strings.Contains(lower, "failed") || strings.Contains(lower, "not found")
}

func (summary *featureLogSummary) consume(text string) {
	trimmed := strings.TrimSpace(text)
	if summary.inHeader {
		if strings.HasPrefix(trimmed, "====") {
			summary.inHeader = false
			return
		}
		key, _, _ := strings.Cut(trimmed, ":")
		if strings.TrimSpace(key) != "Id" {
			summary.fields = append(summary.fields, text)
		}
		return
	}
	if strings.HasPrefix(trimmed, "The following NEW packages will be installed:") || strings.HasPrefix(trimmed, "The following packages will be upgraded:") {
		summary.collectingPackages = true
		return
	}
	if summary.collectingPackages {
		if strings.HasPrefix(text, " ") && trimmed != "" {
			for _, name := range strings.Fields(text) {
				summary.addDependency(name)
			}
			return
		}
		summary.collectingPackages = false
	}
	summary.packageLine(trimmed)
}

func (summary *featureLogSummary) packageLine(text string) {
	if text == "Installing:" || text == "Installing dependencies:" || text == "Installing weak dependencies:" || text == "Upgrading:" {
		summary.packageTable = true
		return
	}
	if summary.packageTable {
		fields := strings.Fields(text)
		if len(fields) >= 5 {
			summary.addDependency(fields[0])
			return
		}
		summary.packageTable = false
	}
	if match := apkInstall.FindStringSubmatch(text); match != nil {
		summary.addDependency(match[1])
		return
	}
	if strings.HasPrefix(text, "Selecting previously unselected package ") {
		summary.addDependency(strings.TrimSuffix(strings.TrimPrefix(text, "Selecting previously unselected package "), "."))
	}
}

func (summary *featureLogSummary) addDependency(name string) {
	for _, existing := range summary.dependencies {
		if name == existing {
			return
		}
	}
	summary.dependencies = append(summary.dependencies, name)
}

func (log *compactBuildLog) String() string {
	var output strings.Builder
	for _, entry := range log.entries {
		if entry.hidden && !log.failed {
			continue
		}
		if entry.feature == nil {
			fmt.Fprintln(&output, entry.text)
		} else {
			entry.feature.render(&output)
		}
	}
	return output.String()
}

func (summary *featureLogSummary) render(output *strings.Builder) {
	fmt.Fprintf(output, "====================== %s ======================\n", summary.name)
	for _, field := range summary.fields {
		fmt.Fprintln(output, field)
	}
	fmt.Fprintln(output, "Dependencies  :")
	for _, name := range summary.dependencies {
		fmt.Fprintln(output, "    - "+name)
	}
	fmt.Fprintln(output, strings.Repeat("=", 72))
}
