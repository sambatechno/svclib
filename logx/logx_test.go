package logx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log"
	"log/slog"
	"os"
	"testing"
)

func decode(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("not one JSON line: %q: %v", buf.String(), err)
	}
	return line
}

func TestNew_WritesGCPSeverityAndMessage(t *testing.T) {
	cases := []struct {
		level slog.Level
		want  string
	}{
		{slog.LevelDebug, "DEBUG"},
		{slog.LevelInfo, "INFO"},
		{slog.LevelWarn, "WARNING"},
		{slog.LevelError, "ERROR"},
		{slog.LevelError + 4, "ERROR"},
		{slog.LevelInfo + 2, "INFO"},
	}
	for _, tc := range cases {
		t.Run(tc.want+"_"+tc.level.String(), func(t *testing.T) {
			var buf bytes.Buffer
			New(&buf, slog.LevelDebug).Log(t.Context(), tc.level, "Error Send Payment Webhook: timeout", "tenant", "t-1")

			line := decode(t, &buf)
			if line["severity"] != tc.want {
				t.Errorf("severity = %v, want %s", line["severity"], tc.want)
			}
			if line["message"] != "Error Send Payment Webhook: timeout" {
				t.Errorf("message = %v", line["message"])
			}
			if line["tenant"] != "t-1" {
				t.Errorf("tenant field lost: %v", line)
			}
			for _, k := range []string{"level", "msg"} {
				if _, ok := line[k]; ok {
					t.Errorf("key %q must be renamed for Cloud Logging: %v", k, line)
				}
			}
		})
	}
}

func TestReplaceAttr_LeavesGroupedKeysAlone(t *testing.T) {
	var buf bytes.Buffer
	New(&buf, slog.LevelInfo).Info("outer", slog.Group("payload", slog.String("msg", "inner"), slog.String("level", "x")))

	line := decode(t, &buf)
	group, _ := line["payload"].(map[string]any)
	if line["message"] != "outer" || group["msg"] != "inner" || group["level"] != "x" {
		t.Errorf("unexpected line: %v", line)
	}
}

func TestNew_RespectsLevel(t *testing.T) {
	var buf bytes.Buffer
	New(&buf, slog.LevelWarn).Info("dropped")
	if buf.Len() != 0 {
		t.Errorf("INFO written below WARN level: %q", buf.String())
	}
}

// withDefault swaps the slog default (and so the log package output) for a
// logger on buf until the test ends.
func withDefault(t *testing.T, buf *bytes.Buffer) {
	t.Helper()
	t.Cleanup(Redirect(buf))
}

func TestDefault_RoutesStdLogAsInfo(t *testing.T) {
	var buf bytes.Buffer
	withDefault(t, &buf)

	log.Printf("Serving gRPC on connection: %d", 50051)

	line := decode(t, &buf)
	if line["severity"] != "INFO" || line["message"] != "Serving gRPC on connection: 50051" {
		t.Errorf("unexpected line: %v", line)
	}
}

func TestFatalf_LogsErrorAndExits(t *testing.T) {
	var buf bytes.Buffer
	withDefault(t, &buf)
	exitCode := -1
	prevExit := osExit
	osExit = func(code int) { exitCode = code }
	t.Cleanup(func() { osExit = prevExit })

	Fatalf("Failed to listen: %v", "address in use")

	line := decode(t, &buf)
	if exitCode != 1 || line["severity"] != "ERROR" || line["message"] != "Failed to listen: address in use" {
		t.Errorf("exit=%d line=%v", exitCode, line)
	}
}

func TestFatalln_LogsErrorAndExits(t *testing.T) {
	var buf bytes.Buffer
	withDefault(t, &buf)
	exitCode := -1
	prevExit := osExit
	osExit = func(code int) { exitCode = code }
	t.Cleanup(func() { osExit = prevExit })

	Fatalln("Failed to register gateway:", errors.New("dial: refused"))

	line := decode(t, &buf)
	if exitCode != 1 || line["severity"] != "ERROR" || line["message"] != "Failed to register gateway: dial: refused" {
		t.Errorf("exit=%d line=%v", exitCode, line)
	}
}

func TestFatal_LogsErrorAndExits(t *testing.T) {
	var buf bytes.Buffer
	withDefault(t, &buf)
	exitCode := -1
	prevExit := osExit
	osExit = func(code int) { exitCode = code }
	t.Cleanup(func() { osExit = prevExit })

	Fatal(errors.New("config: invalid env"))

	line := decode(t, &buf)
	if exitCode != 1 || line["severity"] != "ERROR" || line["message"] != "config: invalid env" {
		t.Errorf("exit=%d line=%v", exitCode, line)
	}
}

func TestReplaceAttr_KeepsCallerLevelField(t *testing.T) {
	var buf bytes.Buffer
	New(&buf, slog.LevelInfo).Info("tier changed", slog.String("level", "gold"))

	line := decode(t, &buf)
	if line["severity"] != "INFO" || line["level"] != "gold" {
		t.Errorf("unexpected line: %v", line)
	}
}

func TestSetDefault_WritesJSONToStdout(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	prevStdout, prevDefault := os.Stdout, slog.Default()
	prevLogOut, prevLogFlags := log.Writer(), log.Flags()
	os.Stdout = w
	t.Cleanup(func() {
		os.Stdout = prevStdout
		slog.SetDefault(prevDefault)
		log.SetOutput(prevLogOut)
		log.SetFlags(prevLogFlags)
	})

	SetDefault()
	slog.Warn("token cache miss")
	log.Print("plain line")
	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}

	lines := bytes.Split(bytes.TrimSpace(out), []byte("\n"))
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %q", out)
	}
	for i, want := range []struct{ severity, message string }{{"WARNING", "token cache miss"}, {"INFO", "plain line"}} {
		var line map[string]any
		if err := json.Unmarshal(lines[i], &line); err != nil {
			t.Fatalf("line %d not JSON: %q", i, lines[i])
		}
		if line["severity"] != want.severity || line["message"] != want.message {
			t.Errorf("line %d = %v, want %+v", i, line, want)
		}
	}
}

func TestFatalIf(t *testing.T) {
	var buf bytes.Buffer
	withDefault(t, &buf)
	exitCode := -1
	prevExit := osExit
	osExit = func(code int) { exitCode = code }
	t.Cleanup(func() { osExit = prevExit })

	FatalIf(nil, "Failed to register gateway")
	if exitCode != -1 || buf.Len() != 0 {
		t.Fatalf("nil error must not log or exit: exit=%d log=%q", exitCode, buf.String())
	}

	FatalIf(errors.New("bad mux"), "Failed to register gateway")
	line := decode(t, &buf)
	if exitCode != 1 || line["severity"] != "ERROR" || line["message"] != "Failed to register gateway: bad mux" {
		t.Errorf("exit=%d line=%v", exitCode, line)
	}
}

func TestRedirect_RestoresStdLog(t *testing.T) {
	prevOut, prevFlags := log.Writer(), log.Flags()
	var buf bytes.Buffer
	restore := Redirect(&buf)

	log.Print("captured")
	slog.Debug("debug kept")
	restore()

	if log.Writer() != prevOut || log.Flags() != prevFlags {
		t.Errorf("log writer/flags not restored")
	}
	lines := bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n"))
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %q", buf.String())
	}
}
