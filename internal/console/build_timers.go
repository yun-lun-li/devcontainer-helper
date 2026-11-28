package console

import (
	"fmt"
	"time"
)

type buildLogTimer struct {
	started time.Time
	stopped time.Time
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
		now = timer.stopped
	}
	seconds := max(0, int64(now.Sub(timer.started)/time.Second))
	return fmt.Sprintf(" (%ds)", seconds)
}

func (log *compactBuildLog) timedEvent(timestamp time.Time, message string) *buildLogTimer {
	log.event(timestamp, message)
	timer := &buildLogTimer{started: timestamp}
	log.entries[len(log.entries)-1].timer = timer
	return timer
}

func (log *compactBuildLog) finish(now time.Time) {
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
	ticker := time.NewTicker(time.Second)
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
	renderLogBox(w.title, w.output(), 0, true, w.rows, w.width)
}
