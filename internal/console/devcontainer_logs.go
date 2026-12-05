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
	if strings.HasPrefix(trimmed, "Herdr machine ") {
		log.event(timestamp, trimmed)
		log.entries[len(log.entries)-1].done = true
		return
	}
	hidden := trimmed == "errors" || strings.HasPrefix(plain, "Start: Run: docker buildx build ") || isDpkgDatabaseProgress(trimmed)
	if isContainerStart(plain) {
		if log.containerTimer == nil {
			log.buildTimer.stop(timestamp)
			log.containerTimer = log.timedEvent(timestamp, "Starting container and running postCreateCommand…")
		}
		hidden = true
	}
	if remoteUser, remoteWorkspaceFolder, ok := parseContainerReady(trimmed); ok {
		log.finish(timestamp)
		if log.deferReady {
			log.pendingReady = &pendingReadyEvent{
				timestamp:             timestamp,
				remoteUser:            remoteUser,
				remoteWorkspaceFolder: remoteWorkspaceFolder,
			}
		} else {
			log.appendReadyEvent(timestamp, remoteUser, remoteWorkspaceFolder)
		}
		hidden = true
	}
	important := isBuildError(trimmed) || strings.HasPrefix(trimmed, "Error:") || strings.HasPrefix(trimmed, "Full log:")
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

func parseContainerReady(text string) (remoteUser, remoteWorkspaceFolder string, ok bool) {
	if !strings.HasPrefix(text, "{") {
		return "", "", false
	}
	var result struct {
		Outcome               string `json:"outcome"`
		RemoteUser            string `json:"remoteUser"`
		RemoteWorkspaceFolder string `json:"remoteWorkspaceFolder"`
	}
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		return "", "", false
	}
	if result.Outcome != "success" || result.RemoteUser == "" || result.RemoteWorkspaceFolder == "" {
		return "", "", false
	}
	return result.RemoteUser, result.RemoteWorkspaceFolder, true
}

func (log *compactBuildLog) appendReadyEvent(timestamp time.Time, remoteUser, remoteWorkspaceFolder string) {
	var elapsed time.Duration
	if !log.operationStarted.IsZero() {
		elapsed = timestamp.Sub(log.operationStarted)
		if elapsed < 0 {
			elapsed = 0
		}
	}
	message := fmt.Sprintf("Ready in %s · %s · %s", elapsed.Round(time.Second), remoteUser, remoteWorkspaceFolder)
	log.event(timestamp, message)
	log.entries[len(log.entries)-1].important = true
}

func (log *compactBuildLog) flushReady(now time.Time) {
	if log.pendingReady == nil {
		return
	}
	timestamp := log.pendingReady.timestamp
	if !log.lastEventTime.IsZero() && log.lastEventTime.After(timestamp) {
		timestamp = log.lastEventTime
		if now.After(timestamp) {
			timestamp = now
		}
	}
	log.appendReadyEvent(timestamp, log.pendingReady.remoteUser, log.pendingReady.remoteWorkspaceFolder)
	log.pendingReady = nil
}
