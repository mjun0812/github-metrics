package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/core"
)

func TestCore_Run_ResolvesAsiaTokyoTimezone(t *testing.T) {
	t.Parallel()

	pc := &plugins.PluginContext{
		Inputs: map[string]any{"config_timezone": "Asia/Tokyo"},
		Data:   plugins.NewData(),
		Now:    time.Now,
	}
	if _, err := core.Plugin.Run(context.Background(), pc); err != nil {
		t.Fatalf("core.Run: %v", err)
	}
	if pc.Data.Config.Timezone.Name != "Asia/Tokyo" {
		t.Fatalf("Timezone.Name = %q, want Asia/Tokyo", pc.Data.Config.Timezone.Name)
	}
	if pc.Data.Config.Timezone.Error != nil {
		t.Fatalf("Timezone.Error = %v, want nil", pc.Data.Config.Timezone.Error)
	}
	if got := pc.Data.Config.Timezone.Loc().String(); got != "Asia/Tokyo" {
		t.Fatalf("Timezone.Loc() = %q, want Asia/Tokyo", got)
	}
}

func TestCore_Run_TimezoneFallsBackToUTC(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		inputs  map[string]any
		wantErr bool
	}{
		"missing":        {inputs: map[string]any{}},
		"invalid IANA":   {inputs: map[string]any{"config_timezone": "Not/AZone"}, wantErr: true},
		"Go Local":       {inputs: map[string]any{"config_timezone": "Local"}, wantErr: true},
		"offset hours":   {inputs: map[string]any{"config_timezone": "UTC+15:00"}, wantErr: true},
		"offset form":    {inputs: map[string]any{"config_timezone": "UTC+5:30"}, wantErr: true},
		"signed minutes": {inputs: map[string]any{"config_timezone": "UTC+05:-1"}, wantErr: true},
		"signed hours":   {inputs: map[string]any{"config_timezone": "UTC++5:00"}, wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pc := &plugins.PluginContext{Inputs: tc.inputs, Data: plugins.NewData(), Now: time.Now}
			if _, err := core.Plugin.Run(context.Background(), pc); err != nil {
				t.Fatalf("core.Run: %v", err)
			}
			if pc.Data.Config.Timezone.Name != "UTC" {
				t.Fatalf("Timezone.Name = %q, want UTC", pc.Data.Config.Timezone.Name)
			}
			if (pc.Data.Config.Timezone.Error != nil) != tc.wantErr {
				t.Fatalf("Timezone.Error = %v, wantErr %v", pc.Data.Config.Timezone.Error, tc.wantErr)
			}
			if pc.Data.Config.Timezone.Loc() != time.UTC {
				t.Fatalf("Timezone.Loc() = %v, want UTC", pc.Data.Config.Timezone.Loc())
			}
		})
	}
}

func TestCore_Run_ResolvesLocale(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		inputs   map[string]any
		wantName string
		wantErr  bool
	}{
		"missing":     {inputs: map[string]any{}, wantName: "en-001"},
		"french":      {inputs: map[string]any{"config_locale_datetime": "fr-FR"}, wantName: "fr"},
		"unsupported": {inputs: map[string]any{"config_locale_datetime": "ar"}, wantName: "en-001", wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pc := &plugins.PluginContext{Inputs: tc.inputs, Data: plugins.NewData(), Now: time.Now}
			if _, err := core.Plugin.Run(context.Background(), pc); err != nil {
				t.Fatalf("core.Run: %v", err)
			}
			if got := pc.Data.Config.DateTimeLocale.Locale.Name(); got != tc.wantName {
				t.Fatalf("Locale.Name() = %q, want %q", got, tc.wantName)
			}
			if (pc.Data.Config.DateTimeLocale.Error != nil) != tc.wantErr {
				t.Fatalf("Locale.Error = %v, wantErr %v", pc.Data.Config.DateTimeLocale.Error, tc.wantErr)
			}
		})
	}
}

func TestCore_Run_InitializesComputedRepositoriesLanguages(t *testing.T) {
	t.Parallel()

	pc := &plugins.PluginContext{Data: plugins.NewData(), Now: time.Now}
	if _, err := core.Plugin.Run(context.Background(), pc); err != nil {
		t.Fatalf("core.Run: %v", err)
	}
	if pc.Data.Computed.Repositories.Languages == nil {
		t.Fatalf("Computed.Repositories.Languages should be non-nil after core.Run")
	}
}

func TestCore_BooleanAndDisplayAndDebugFlags(t *testing.T) {
	t.Parallel()

	pc := &plugins.PluginContext{
		Inputs: map[string]any{
			"config_animations": "no",
			"config_base64":     true,
			"config_display":    "regular",
			"debug_flags":       []string{"a", "b"},
		},
		Data: plugins.NewData(),
		Now:  time.Now,
	}
	if _, err := core.Plugin.Run(context.Background(), pc); err != nil {
		t.Fatalf("core.Run: %v", err)
	}
	if pc.Data.Config.Animations {
		t.Errorf("Animations should be false")
	}
	if !pc.Data.Config.Base64 {
		t.Errorf("Base64 should be true")
	}
	if pc.Data.Config.Display != "regular" {
		t.Errorf("Display = %q", pc.Data.Config.Display)
	}
	if len(pc.Data.Config.DebugFlags) != 2 {
		t.Errorf("DebugFlags len = %d", len(pc.Data.Config.DebugFlags))
	}
}

func TestCore_BooleanDefaults(t *testing.T) {
	t.Parallel()

	pc := &plugins.PluginContext{Inputs: map[string]any{}, Data: plugins.NewData(), Now: time.Now}
	if _, err := core.Plugin.Run(context.Background(), pc); err != nil {
		t.Fatalf("core.Run: %v", err)
	}
	if !pc.Data.Config.Animations {
		t.Errorf("Animations should default to true")
	}
	if !pc.Data.Config.Base64 {
		t.Errorf("Base64 should default to true")
	}
}

// A fixed offset in the form the profile timezone warning suggests
// resolves to that offset.
func TestCore_Run_ResolvesFixedOffsetTimezone(t *testing.T) {
	t.Parallel()
	for name, wantSeconds := range map[string]int{
		"UTC+05:30": 5*3600 + 1800,
		"UTC-03:30": -(3*3600 + 1800),
		"UTC+14:00": 14 * 3600,
	} {
		pc := &plugins.PluginContext{Inputs: map[string]any{"config_timezone": name}, Data: plugins.NewData()}
		if _, err := core.Plugin.Run(context.Background(), pc); err != nil {
			t.Fatalf("core.Run: %v", err)
		}
		timezone := pc.Data.Config.Timezone
		_, seconds := time.Now().In(timezone.Loc()).Zone()
		if timezone.Name != name || timezone.Error != nil || seconds != wantSeconds {
			t.Errorf("%s: Timezone = %q (error %v) at %ds, want %q at %ds", name, timezone.Name, timezone.Error, seconds, name, wantSeconds)
		}
	}
}
