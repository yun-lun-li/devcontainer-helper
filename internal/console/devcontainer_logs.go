package console

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func (log *compactBuildLog) devcontainerLine(line, plain string) {
	timestamp := buildLineTime(line)
	trimmed := strings.TrimSpace(plain)
	hidden := trimmed == "errors" || strings.HasPrefix(plain, "Start: Run: docker buildx build ") || isDpkgDatabaseProgress(trimmed)
	if isContainerStart(plain) {
		if log.containerTimer == nil {
			log.buildTimer.stop(timestamp)
			log.containerTimer = log.timedEvent(timestamp, "Starting container and running postCreateCommand…")
		}
		hidden = true
	}
	var elapsed time.Duration
	if !log.operationStarted.IsZero() {
		elapsed = timestamp.Sub(log.operationStarted)
	}
	if message := containerReadyMessage(trimmed, elapsed); message != "" {
		log.finish(timestamp)
		log.event(timestamp, message)
		log.entries[len(log.entries)-1].important = true
		hidden = true
	}
	important := isBuildError(trimmed) || strings.HasPrefix(trimmed, "Error:") || strings.HasPrefix(trimmed, "Full log:") || strings.HasPrefix(trimmed, "Herdr machine ")
	var phase *buildLogTimer
	if !hidden && log.containerTimer.running() {
		phase = log.containerTimer
	}
	log.entries = append(log.entries, buildLogEntry{text: line, hidden: hidden, phase: phase, important: important})
}

func isDpkgDatabaseProgress(text string) bool {
	return strings.HasPrefix(text, "(Reading database ...")
}

func isContainerStart(text string) bool {
	return strings.HasPrefix(text, "Start: Run: docker run ") || text == "Container started" ||
		strings.HasPrefix(text, "Running the postCreateCommand from devcontainer.json")
}

func containerReadyMessage(text string, elapsed time.Duration) string {
	if !strings.HasPrefix(text, "{") {
		return ""
	}
	var result struct {
		Outcome               string `json:"outcome"`
		RemoteUser            string `json:"remoteUser"`
		RemoteWorkspaceFolder string `json:"remoteWorkspaceFolder"`
	}
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		return ""
	}
	if result.Outcome != "success" || result.RemoteUser == "" || result.RemoteWorkspaceFolder == "" {
		return ""
	}
	return fmt.Sprintf("Ready in %s · %s · %s", elapsed.Round(time.Second), result.RemoteUser, result.RemoteWorkspaceFolder)
}
