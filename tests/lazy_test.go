package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/olekukonko/ll"
	"github.com/olekukonko/ll/lh"
	"github.com/olekukonko/ll/lx"
)

func newBufferLogger(level lx.LevelType) (*ll.Logger, *bytes.Buffer) {
	buf := &bytes.Buffer{}
	logger := ll.New("lazy",
		ll.WithHandler(lh.NewTextHandler(buf)),
		ll.WithLevel(level),
	).Enable()
	return logger, buf
}

func TestReportSkipsFilteredLevel(t *testing.T) {
	logger, buf := newBufferLogger(lx.LevelInfo)

	calls := 0
	logger.Report(lx.LevelDebug, func() string {
		calls++
		return "debug only"
	})
	if calls != 0 {
		t.Fatalf("Report built the message %d times at a filtered level", calls)
	}
	if buf.Len() != 0 {
		t.Fatalf("unexpected output: %q", buf.String())
	}

	logger.Report(lx.LevelInfo, func() string {
		calls++
		return "visible"
	})
	if calls != 1 {
		t.Fatalf("Report calls = %d, want 1", calls)
	}
	if !strings.Contains(buf.String(), "visible") {
		t.Fatalf("missing message in output: %q", buf.String())
	}
}

func TestReportLevelFiltering(t *testing.T) {
	tests := []struct {
		level lx.LevelType
		want  bool
	}{
		{lx.LevelDebug, false},
		{lx.LevelInfo, true},
		{lx.LevelWarn, false},
		{lx.LevelError, false},
	}
	for _, tt := range tests {
		logger, buf := newBufferLogger(lx.LevelInfo)
		called := false
		logger.Report(tt.level, func() string {
			called = true
			return "message"
		})
		if called != tt.want {
			t.Errorf("level %v: message built = %v, want %v", tt.level, called, tt.want)
		}
		if got := buf.Len() > 0; got != tt.want {
			t.Errorf("level %v: wrote output = %v, want %v", tt.level, got, tt.want)
		}
	}
}

func TestLazySkipsEvaluationWhenFiltered(t *testing.T) {
	logger, buf := newBufferLogger(lx.LevelInfo)

	calls := 0
	lazy := ll.Lazy(func() map[string]int {
		calls++
		return map[string]int{"a": 1}
	})
	logger.Debugf("value=%v", lazy)
	logger.Debug(lazy)
	logger.Log(lx.LevelDebug, lazy)

	if calls != 0 {
		t.Fatalf("lazy value evaluated %d times while Debug is filtered", calls)
	}
	if buf.Len() != 0 {
		t.Fatalf("unexpected output: %q", buf.String())
	}
}

func TestLazyRendersWhenEnabled(t *testing.T) {
	logger, buf := newBufferLogger(lx.LevelDebug)

	calls := 0
	logger.Debugf("value=%v", ll.Lazy(func() map[string]int {
		calls++
		return map[string]int{"a": 1}
	}))

	if calls != 1 {
		t.Fatalf("lazy value evaluated %d times, want 1", calls)
	}
	if !strings.Contains(buf.String(), "value=map[a:1]") {
		t.Fatalf("unexpected output: %q", buf.String())
	}
}

func TestLazyZeroValue(t *testing.T) {
	var v lx.Lazy
	if got := v.String(); got != "" {
		t.Fatalf("zero value rendered %q, want empty", got)
	}
	data, err := v.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	if string(data) != "null" {
		t.Fatalf("zero value marshalled to %s, want null", data)
	}
}

func TestLazyMethodForm(t *testing.T) {
	logger, _ := newBufferLogger(lx.LevelDebug)
	if got := logger.Lazy(func() any { return "x" }).String(); got != "x" {
		t.Fatalf("Lazy rendered %q, want x", got)
	}
}

func TestLazyJSONField(t *testing.T) {
	buf := &bytes.Buffer{}
	logger := ll.New("lazy", ll.WithHandler(lh.NewJSONHandler(buf))).Enable()

	logger.Fields("payload", ll.Lazy(func() map[string]int {
		return map[string]int{"n": 2}
	})).Info("payload")

	var out struct {
		Fields map[string]any `json:"fields"`
	}
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("decode output %q: %v", buf.String(), err)
	}
	payload, ok := out.Fields["payload"].(map[string]any)
	if !ok {
		t.Fatalf("payload field = %#v", out.Fields["payload"])
	}
	if payload["n"] != float64(2) {
		t.Fatalf("payload[n] = %#v, want 2", payload["n"])
	}
}

func TestCallHandsOverLogger(t *testing.T) {
	logger, buf := newBufferLogger(lx.LevelDebug)

	var got *ll.Logger
	logger.Call(func(l *ll.Logger) {
		got = l
		l.Debug("inside call")
	})

	if got != logger {
		t.Fatalf("Call handed over %p, want %p", got, logger)
	}
	if !strings.Contains(buf.String(), "inside call") {
		t.Fatalf("unexpected output: %q", buf.String())
	}
}

func TestCallSkippedWhenDisabled(t *testing.T) {
	logger, buf := newBufferLogger(lx.LevelDebug)
	logger.Disable()

	ran := false
	logger.CallFn(func() { ran = true })
	if ran {
		t.Fatal("CallFn ran while the logger is disabled")
	}
	if buf.Len() != 0 {
		t.Fatalf("unexpected output: %q", buf.String())
	}
}

func TestCallSkippedWhenSuspended(t *testing.T) {
	logger, _ := newBufferLogger(lx.LevelDebug)
	logger.Suspend()

	if ran := callFnRan(logger); ran {
		t.Fatal("CallFn ran while the logger is suspended")
	}

	logger.Resume()
	if ran := callFnRan(logger); !ran {
		t.Fatal("CallFn did not run after Resume")
	}
}

func callFnRan(logger *ll.Logger) bool {
	ran := false
	logger.CallFn(func() { ran = true })
	return ran
}

func TestFormattedMethodsEvaluateOnlyWhenEnabled(t *testing.T) {
	tests := []struct {
		name     string
		filtered lx.LevelType
		call     func(l *ll.Logger, v lx.Lazy)
	}{
		{"Debugf", lx.LevelInfo, func(l *ll.Logger, v lx.Lazy) { l.Debugf("v=%v", v) }},
		{"Infof", lx.LevelNone, func(l *ll.Logger, v lx.Lazy) { l.Infof("v=%v", v) }},
		{"Warnf", lx.LevelInfo, func(l *ll.Logger, v lx.Lazy) { l.Warnf("v=%v", v) }},
		{"Errorf", lx.LevelWarn, func(l *ll.Logger, v lx.Lazy) { l.Errorf("v=%v", v) }},
		{"Printf", lx.LevelNone, func(l *ll.Logger, v lx.Lazy) { l.Printf("v=%v", v) }},
		{"Stackf", lx.LevelWarn, func(l *ll.Logger, v lx.Lazy) { l.Stackf("v=%v", v) }},
	}

	for _, tt := range tests {
		t.Run(tt.name+" filtered", func(t *testing.T) {
			logger, buf := newBufferLogger(tt.filtered)
			calls := 0
			tt.call(logger, ll.Lazy(func() int { calls++; return 1 }))
			if calls != 0 {
				t.Fatalf("value evaluated %d times, want 0", calls)
			}
			if buf.Len() != 0 {
				t.Fatalf("unexpected output: %q", buf.String())
			}
		})

		t.Run(tt.name+" enabled", func(t *testing.T) {
			logger, buf := newBufferLogger(lx.LevelDebug)
			calls := 0
			tt.call(logger, ll.Lazy(func() int { calls++; return 1 }))
			if calls != 1 {
				t.Fatalf("value evaluated %d times, want 1", calls)
			}
			if !strings.Contains(buf.String(), "v=1") {
				t.Fatalf("unexpected output: %q", buf.String())
			}
		})
	}
}

func TestCallCtxAttachesContextFields(t *testing.T) {
	type key struct{}
	extract := func(ctx context.Context) []lx.Field {
		if v, ok := ctx.Value(key{}).(string); ok {
			return []lx.Field{{Key: "trace_id", Value: v}}
		}
		return nil
	}

	buf := &bytes.Buffer{}
	logger := ll.New("lazy",
		ll.WithHandler(lh.NewTextHandler(buf)),
		ll.WithContextExtractor(extract),
	).Enable()

	ctx := context.WithValue(context.Background(), key{}, "trace-1")
	logger.CallCtx(ctx, func(l *ll.Logger) {
		l.Info("handled")
	})

	out := buf.String()
	if !strings.Contains(out, "trace_id=trace-1") {
		t.Fatalf("expected context fields on entries, got %q", out)
	}
	if !strings.Contains(out, "handled") {
		t.Fatalf("missing message: %q", out)
	}
}

func TestCallCtxRunsWithDoneContext(t *testing.T) {
	logger, buf := newBufferLogger(lx.LevelDebug)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	logger.CallCtx(ctx, func(l *ll.Logger) {
		l.Info("timed out")
	})

	if !strings.Contains(buf.String(), "timed out") {
		t.Fatalf("a done context must not drop entries: %q", buf.String())
	}
}

func TestCallCtxNilContext(t *testing.T) {
	logger, buf := newBufferLogger(lx.LevelDebug)

	logger.CallCtx(nil, func(l *ll.Logger) {
		if l != logger {
			t.Fatal("nil context should hand over the receiver")
		}
		l.Info("nil ctx")
	})

	if !strings.Contains(buf.String(), "nil ctx") {
		t.Fatalf("unexpected output: %q", buf.String())
	}
}

func TestCallCtxSkippedWhenDisabled(t *testing.T) {
	logger, _ := newBufferLogger(lx.LevelDebug)
	logger.Disable()

	ran := false
	logger.CallCtx(context.Background(), func(*ll.Logger) { ran = true })
	if ran {
		t.Fatal("CallCtx ran while the logger is disabled")
	}
}

func TestReportRunsMiddleware(t *testing.T) {
	logger, buf := newBufferLogger(lx.LevelDebug)
	seen := 0
	logger.Use(ll.Middle(func(e *lx.Entry) error {
		seen++
		e.Fields = append(e.Fields, lx.Field{Key: "mw", Value: true})
		return nil
	}))

	logger.Report(lx.LevelInfo, func() string { return "through middleware" })

	if seen != 1 {
		t.Fatalf("middleware saw %d entries, want 1", seen)
	}
	if out := buf.String(); !strings.Contains(out, "through middleware") || !strings.Contains(out, "mw=true") {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestReportStillDropsWhenMiddlewareRejects(t *testing.T) {
	logger, buf := newBufferLogger(lx.LevelDebug)
	logger.Use(ll.Middle(func(*lx.Entry) error { return errors.New("drop") }))

	calls := 0
	logger.Report(lx.LevelInfo, func() string {
		calls++
		return "dropped"
	})

	if calls != 1 {
		t.Fatalf("Report ran fn %d times, want 1", calls)
	}
	if buf.Len() != 0 {
		t.Fatalf("middleware rejection should write nothing, got %q", buf.String())
	}
}

func TestLazyTextField(t *testing.T) {
	logger, buf := newBufferLogger(lx.LevelInfo)

	logger.Fields("payload", ll.Lazy(func() map[string]int {
		return map[string]int{"n": 2}
	})).Info("payload")

	if out := buf.String(); !strings.Contains(out, "payload=map[n:2]") {
		t.Fatalf("unexpected output: %q", out)
	}
}

func TestCallFiltersEachLineInsideBlock(t *testing.T) {
	logger, buf := newBufferLogger(lx.LevelInfo)

	logger.Call(func(l *ll.Logger) {
		l.Debug("debug line")
		l.Info("info line")
	})

	out := buf.String()
	if strings.Contains(out, "debug line") {
		t.Fatalf("filtered debug line was emitted: %q", out)
	}
	if !strings.Contains(out, "info line") {
		t.Fatalf("info line missing: %q", out)
	}
}
