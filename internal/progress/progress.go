package progress

import "fmt"

// Level describes the severity or kind of a progress event.
type Level string

const (
	LevelInfo Level = "info"
	LevelPass Level = "pass"
	LevelWarn Level = "warn"
	LevelFail Level = "fail"
	LevelStep Level = "step"
)

// Event represents a structured progress notification from a lifecycle operation.
type Event struct {
	Level   Level  `json:"level"`
	Message string `json:"message"`
	Step    int    `json:"step,omitempty"`
	Total   int    `json:"total,omitempty"`
}

// Sink receives structured progress events.
type Sink interface {
	Emit(Event)
}

// SinkFunc adapts a function into a Sink.
type SinkFunc func(Event)

// Emit forwards the event to the wrapped function when non-nil.
func (f SinkFunc) Emit(event Event) {
	if f != nil {
		f(event)
	}
}

// NopSink discards all progress events.
var NopSink Sink = SinkFunc(nil)

// Emit sends an event to sink if non-nil.
func Emit(sink Sink, event Event) {
	if sink != nil {
		sink.Emit(event)
	}
}

// Info emits an informational progress event.
func Info(sink Sink, message string) {
	Emit(sink, Event{Level: LevelInfo, Message: message})
}

// Pass emits a success progress event.
func Pass(sink Sink, message string) {
	Emit(sink, Event{Level: LevelPass, Message: message})
}

// Warn emits a warning progress event.
func Warn(sink Sink, message string) {
	Emit(sink, Event{Level: LevelWarn, Message: message})
}

// Fail emits a failure progress event.
func Fail(sink Sink, message string) {
	Emit(sink, Event{Level: LevelFail, Message: message})
}

// Step emits a numbered step progress event.
func Step(sink Sink, step, total int, message string) {
	Emit(sink, Event{Level: LevelStep, Step: step, Total: total, Message: message})
}

// Infof emits a formatted informational progress event.
func Infof(sink Sink, format string, args ...any) {
	Info(sink, fmt.Sprintf(format, args...))
}

// Warnf emits a formatted warning progress event.
func Warnf(sink Sink, format string, args ...any) {
	Warn(sink, fmt.Sprintf(format, args...))
}

// Failf emits a formatted failure progress event.
func Failf(sink Sink, format string, args ...any) {
	Fail(sink, fmt.Sprintf(format, args...))
}
