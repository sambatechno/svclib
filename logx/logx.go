// Package logx sets up the process-wide slog logger so plain log lines reach
// GCP Cloud Logging with a severity.
//
// Cloud Run reads a JSON log line's level only from "severity" and its text
// from "message". A plain log.Printf line, or slog's default "level"/"msg"
// keys, land with severity DEFAULT, so alerts on ERROR never see them.
//
// main calls SetDefault once at startup, before anything logs. After that:
//   - slog.Error / slog.Warn / slog.Info write JSON with the right severity;
//   - the standard log package (log.Printf) goes through the same handler at
//     INFO, so lines that are only informational can stay as they are;
//   - Fatal, Fatalf, Fatalln and FatalIf replace log.Fatal*, whose line would
//     otherwise be INFO, and log at ERROR before exiting.
//
// It complements the logger package: logger is a structured logger with
// stack traces and Sentry; logx fixes the severity of slog and the standard
// log package with no change at the call sites.
package logx

import (
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"strings"
)

// Keys Cloud Logging reads from a JSON log line on Cloud Run.
const (
	SeverityKey = "severity"
	MessageKey  = "message"
)

// New returns a JSON logger on w whose lines carry "severity" and "message".
func New(w io.Writer, level slog.Leveler) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level, ReplaceAttr: ReplaceAttr}))
}

// SetDefault makes a JSON logger on stdout the slog default (and with it the
// output of the standard log package).
func SetDefault() {
	slog.SetDefault(New(os.Stdout, slog.LevelInfo))
}

// Redirect makes a logger on w the slog default (and so the output of the
// standard log package) and returns a func that puts back the previous
// default, log writer and log flags. Tests use it to read log lines;
// slog.SetDefault(prev) alone leaves the log package writing to w.
func Redirect(w io.Writer) (restore func()) {
	prev, prevOut, prevFlags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(New(w, slog.LevelDebug))
	return func() {
		slog.SetDefault(prev)
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
	}
}

// ReplaceAttr renames slog's top-level level/msg keys to the keys Cloud
// Logging reads and maps the level to a Cloud Logging severity name. Keys
// inside groups are left alone.
func ReplaceAttr(groups []string, a slog.Attr) slog.Attr {
	if len(groups) > 0 {
		return a
	}
	switch a.Key {
	case slog.LevelKey:
		// The handler's own level is a slog.Level. Any other "level" is a
		// caller's field; renaming it would clash with "severity".
		if lvl, ok := a.Value.Any().(slog.Level); ok {
			return slog.String(SeverityKey, Severity(lvl))
		}
	case slog.MessageKey:
		a.Key = MessageKey
	}
	return a
}

// Severity maps an slog level to a Cloud Logging severity. Cloud Logging
// spells WARN as WARNING; levels between the named ones round down.
func Severity(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "ERROR"
	case l >= slog.LevelWarn:
		return "WARNING"
	case l >= slog.LevelInfo:
		return "INFO"
	default:
		return "DEBUG"
	}
}

// Fatalf logs the formatted message at ERROR and exits with status 1. Use it
// instead of log.Fatalf, whose line would otherwise be INFO.
func Fatalf(format string, args ...any) {
	slog.Error(fmt.Sprintf(format, args...))
	osExit(1)
}

// Fatal logs fmt.Sprint(v...) at ERROR and exits with status 1, like
// log.Fatal but with a severity Cloud Logging can read.
func Fatal(v ...any) {
	slog.Error(fmt.Sprint(v...))
	osExit(1)
}

// Fatalln logs its operands like log.Fatalln (space-separated) at ERROR and
// exits with status 1, with a severity Cloud Logging can read.
func Fatalln(v ...any) {
	slog.Error(strings.TrimSuffix(fmt.Sprintln(v...), "\n"))
	osExit(1)
}

// FatalIf calls Fatalf("<msg>: <err>") when err is not nil, so a startup
// check is one line.
func FatalIf(err error, msg string) {
	if err != nil {
		Fatalf("%s: %v", msg, err)
	}
}

// osExit is a variable so tests can check the Fatal functions without ending
// the process.
var osExit = os.Exit
