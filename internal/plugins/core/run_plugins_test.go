package core_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/core"
	"github.com/mjun0812/github-metrics/internal/privacy"
)

type stubPlugin struct {
	name string
	run  func(ctx context.Context, pc *plugins.PluginContext) (any, error)
}

func (s *stubPlugin) Name() string { return s.name }
func (s *stubPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	return s.run(ctx, pc)
}

// fakeTB collects every cleanup callback `plugins.RegisterForTest`
// schedules. Earlier versions retained only the last fn, which caused
// all-but-the-last stub to leak into the global registry once
// registerStubs returned — masking parallel-runner regressions in any
// test that registered more than one stub.
type fakeTB struct{ cleanupFns []func() }

func (f *fakeTB) Helper()                           {}
func (f *fakeTB) Cleanup(fn func())                 { f.cleanupFns = append(f.cleanupFns, fn) }
func (f *fakeTB) Fatalf(format string, args ...any) {}

// registerStubs registers each stub and arranges cleanup so that
// subsequent tests start from the original registry (which still
// contains the core plugin from its package init). Cleanup runs in
// LIFO order to match testing.T.Cleanup semantics.
func registerStubs(t *testing.T, stubs ...*stubPlugin) {
	t.Helper()
	tb := &fakeTB{}
	for _, s := range stubs {
		plugins.RegisterForTest(tb, s)
	}
	t.Cleanup(func() {
		for i := len(tb.cleanupFns) - 1; i >= 0; i-- {
			tb.cleanupFns[i]()
		}
	})
}

func TestRunPlugins_AggregatesSuccessErrorPanic(t *testing.T) {
	successCalls := atomic.Int32{}
	registerStubs(
		t,
		&stubPlugin{
			name: "stub-success",
			run: func(ctx context.Context, pc *plugins.PluginContext) (any, error) {
				successCalls.Add(1)
				return "ok-payload", nil
			},
		},
		&stubPlugin{
			name: "stub-error",
			run: func(ctx context.Context, pc *plugins.PluginContext) (any, error) {
				return nil, errors.New("boom")
			},
		},
		&stubPlugin{
			name: "stub-panic",
			run: func(ctx context.Context, pc *plugins.PluginContext) (any, error) {
				panic("kaboom")
			},
		},
	)

	pc := &plugins.PluginContext{Data: plugins.NewData(), Inputs: map[string]any{}}

	if err := core.RunPlugins(context.Background(), pc, 3); err != nil {
		t.Fatalf("RunPlugins: %v", err)
	}

	if successCalls.Load() != 1 {
		t.Errorf("expected stub-success to run once, got %d", successCalls.Load())
	}
	if v, ok := pc.Data.GetPlugin("stub-success"); !ok || v != "ok-payload" {
		t.Errorf("stub-success result = %v (ok=%v)", v, ok)
	}
	if v, ok := pc.Data.GetPlugin("stub-error"); !ok || v == nil {
		t.Errorf("stub-error not recorded")
	} else if _, isErr := v.(error); !isErr {
		t.Errorf("stub-error should be stored as error, got %T", v)
	}
	if v, ok := pc.Data.GetPlugin("stub-panic"); !ok {
		t.Errorf("stub-panic not recorded")
	} else {
		var retry *xerrors.RetryableError
		err, isErr := v.(error)
		if !isErr || !xerrors.As(err, &retry) {
			t.Errorf("stub-panic should wrap into *RetryableError, got %T (%v)", v, v)
		}
	}
}

func TestRunPlugins_ParallelZeroUsesGOMAXPROCS(t *testing.T) {
	// parallel<=0 must fall back to GOMAXPROCS. The exact value is
	// runtime-dependent; assert that the call still completes
	// successfully and runs every registered stub.
	visited := atomic.Int32{}
	stubs := make([]*stubPlugin, 0, 4)
	for _, name := range []string{"alpha", "bravo", "charlie", "delta"} {
		stubs = append(stubs, &stubPlugin{
			name: "fan-" + name,
			run: func(ctx context.Context, pc *plugins.PluginContext) (any, error) {
				visited.Add(1)
				return nil, nil
			},
		})
	}
	registerStubs(t, stubs...)

	pc := &plugins.PluginContext{Data: plugins.NewData()}
	if err := core.RunPlugins(context.Background(), pc, 0); err != nil {
		t.Fatalf("RunPlugins: %v", err)
	}
	if visited.Load() != 4 {
		t.Fatalf("visited = %d, want 4", visited.Load())
	}
}

func TestRunPlugins_NilContextErrors(t *testing.T) {
	if err := core.RunPlugins(context.Background(), nil, 1); err == nil {
		t.Fatalf("expected error for nil PluginContext")
	}
}

// TestRunPlugins_RedactsPluginErrors asserts the error a plugin returns,
// or its panic, is recorded with private repository names replaced,
// and still unwraps to the original error.
func TestRunPlugins_RedactsPluginErrors(t *testing.T) {
	sentinel := errors.New("Could not resolve to a Repository with the name 'acme/secret'")
	registerStubs(
		t,
		&stubPlugin{
			name: "stub-private-error",
			run: func(ctx context.Context, pc *plugins.PluginContext) (any, error) {
				return nil, sentinel
			},
		},
		&stubPlugin{
			name: "stub-private-panic",
			run: func(ctx context.Context, pc *plugins.PluginContext) (any, error) {
				panic("acme/secret exploded")
			},
		},
	)
	private := privacy.New(privacy.GitHubID)
	private.Name("acme/secret", "77", true)
	data := plugins.NewData()
	data.SetPrivateRepos(private)
	pc := &plugins.PluginContext{Data: data, Inputs: map[string]any{}}
	if err := core.RunPlugins(context.Background(), pc, 2); err != nil {
		t.Fatalf("RunPlugins: %v", err)
	}
	for name, want := range map[string]string{
		"stub-private-error": "Could not resolve to a Repository with the name '(private 77)'",
		"stub-private-panic": `retryable: plugin "stub-private-panic" panicked: (private 77) exploded`,
	} {
		value, _ := pc.Data.GetPlugin(name)
		err, isErr := value.(error)
		if !isErr {
			t.Fatalf("%s: recorded %T, want an error", name, value)
		}
		if err.Error() != want {
			t.Errorf("%s: error = %q, want %q", name, err.Error(), want)
		}
	}
	value, _ := pc.Data.GetPlugin("stub-private-error")
	if err, _ := value.(error); !errors.Is(err, sentinel) {
		t.Errorf("redacted error does not unwrap to the plugin's error")
	}
}
