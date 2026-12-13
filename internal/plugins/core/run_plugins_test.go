package core_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/core"
)

type stubPlugin struct {
	name string
	run  func(ctx context.Context, pc *plugins.PluginContext) (any, error)
}

func (s *stubPlugin) Name() string { return s.name }
func (s *stubPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	return s.run(ctx, pc)
}

func registerStubs(t *testing.T, stubs ...*stubPlugin) {
	t.Helper()
	for _, stub := range stubs {
		plugins.RegisterForTest(t, stub)
	}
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

	for _, parallelism := range []int{0, 3} {
		successCalls.Store(0)
		pc := &plugins.PluginContext{Data: plugins.NewData(), Inputs: map[string]any{}}

		if err := core.RunPlugins(context.Background(), pc, parallelism); err != nil {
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
}

func TestRunPlugins_NilContextErrors(t *testing.T) {
	if err := core.RunPlugins(context.Background(), nil, 1); err == nil {
		t.Fatalf("expected error for nil PluginContext")
	}
}
