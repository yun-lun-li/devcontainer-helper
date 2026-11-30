package console

import (
	"fmt"
	"time"
)

var buildSpinnerFrames = []rune{'⠋', '⠙', '⠹', '⠸', '⠼', '⠴', '⠦', '⠧', '⠇', '⠏'}

type buildLogTimer struct {
	started time.Time
	stopped time.Time
}

func (timer *buildLogTimer) running() bool {
	return timer != nil && !timer.started.IsZero() && timer.stopped.IsZero()
}

func (timer *buildLogTimer) stop(now time.Time) {
	if timer != nil && timer.stopped.IsZero() {
		timer.stopped = now
	}
}

func (timer *buildLogTimer) suffix(now time.Time) string {
	if timer == nil || timer.started.IsZero() {
		return ""
	}
	if !timer.stopped.IsZero() {
		seconds := max(0, int64(timer.stopped.Sub(timer.started)/time.Second))
		return fmt.Sprintf(" (%ds)", seconds)
	}
	seconds := max(0, int64(now.Sub(timer.started)/time.Second))
	return fmt.Sprintf(" (%ds) %c", seconds, buildSpinnerFrame(now))
}

func buildSpinnerFrame(now time.Time) rune {
	index := (now.UnixMilli() / 100) % int64(len(buildSpinnerFrames))
	if index < 0 {
		index += int64(len(buildSpinnerFrames))
	}
	return buildSpinnerFrames[index]
}

func (log *compactBuildLog) timedEvent(timestamp time.Time, message string) *buildLogTimer {
	log.event(timestamp, message)
	timer := &buildLogTimer{started: timestamp}
	log.entries[len(log.entries)-1].timer = timer
	return timer
}

func (log *compactBuildLog) finish(now time.Time) {
	log.finished = true
	log.buildTimer.stop(now)
	log.containerTimer.stop(now)
	for _, step := range log.steps {
		step.timer.stop(now)
	}
}

func (w *liveLogWriter) startRefresh() func() {
	if !screenActive {
		return func() {}
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ticker.C:
				w.refresh()
			case <-stop:
				return
			}
		}
	}()
	return func() {
		ticker.Stop()
		close(stop)
		<-done
	}
}

func (w *liveLogWriter) refresh() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.renderLocked()
}
