package watchdog

import (
	"context"
	"testing"
)

func TestKeepAwakeManagerAutoAlwaysOff(t *testing.T) {
	m := &KeepAwakeManager{
		mode:   "auto",
		tool:   "caffeinate",
		dryRun: true,
	}

	// Auto mode with 0 active runs stays standby (inactive).
	changed, st := m.Sync("auto", 0, 300)
	if changed || st.Active {
		t.Fatalf("expected standby with 0 active runs, got changed=%v st=%+v", changed, st)
	}

	// Auto mode with 2 active runs engages keep-awake immediately.
	changed, st = m.Sync("auto", 2, 300)
	if !changed || !st.Active || st.PID == 0 {
		t.Fatalf("expected keep-awake active for 2 runs, got changed=%v st=%+v", changed, st)
	}

	// Repeated sync with active runs does not flap.
	changed, st = m.Sync("auto", 1, 300)
	if changed || !st.Active {
		t.Fatalf("expected steady active state, got changed=%v st=%+v", changed, st)
	}

	// Auto mode with 0 active runs releases cleanly.
	changed, st = m.Sync("auto", 0, 300)
	if !changed || st.Active {
		t.Fatalf("expected release when idle, got changed=%v st=%+v", changed, st)
	}

	// Always mode holds keep-awake even with 0 active runs.
	changed, st = m.Sync("always", 0, 300)
	if !changed || !st.Active {
		t.Fatalf("expected active in always mode, got changed=%v st=%+v", changed, st)
	}

	// Off mode releases immediately even with active runs.
	changed, st = m.Sync("off", 3, 300)
	if !changed || st.Active {
		t.Fatalf("expected inactive in off mode, got changed=%v st=%+v", changed, st)
	}
}

func TestProbeHostTelemetryAndIntegrations(t *testing.T) {
	ctx := context.Background()
	tel := ProbeHostTelemetry(ctx, t.TempDir(), 15)
	if tel.OS == "" || tel.Arch == "" || tel.CapturedAt == "" {
		t.Fatalf("unexpected host telemetry: %+v", tel)
	}
	igs := ProbeIntegrations(ctx, "127.0.0.1:8443", "test-topic", "", true)
	if len(igs) < 4 {
		t.Fatalf("expected >=4 integrations, got %d", len(igs))
	}
	foundAlerts := false
	foundOrca := false
	for _, ig := range igs {
		if ig.ID == "alerts" && ig.Connected {
			foundAlerts = true
		}
		if ig.ID == "orca" && ig.SetupCommand == "brew install --cask stablyai/orca/orca" {
			foundOrca = true
		}
	}
	if !foundAlerts {
		t.Fatalf("expected alerts integration connected when ntfy_topic is set: %+v", igs)
	}
	if !foundOrca {
		t.Fatalf("expected orca ADE integration probe with brew cask setup command: %+v", igs)
	}
}
