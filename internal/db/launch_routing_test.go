package db

import (
	"math"
	"testing"
	"time"

	"github.com/argus-foundry/argus/internal/launchrouting"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/testutil"
)

func TestLaunchStoreScopesTelemetryAuthAndDecisions(t *testing.T) {
	d := testDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	quota := launchrouting.QuotaKey{Domain: "claude", Account: "default"}
	target := launchrouting.Target{Backend: "pi", Model: "anthropic/claude-sonnet-5-5", Quota: quota}
	telemetry := launchrouting.Telemetry{PublishedAt: now, Quotas: []launchrouting.QuotaReading{{Key: quota, Windows: map[launchrouting.Window]launchrouting.Observation{launchrouting.Weekly: {Percent: 78, ObservedAt: now}}}}}
	auth := launchrouting.AuthSnapshot{CheckedAt: now, Ready: []launchrouting.Target{target}}
	route := launchrouting.Projection{State: "applied", At: now, Decision: launchrouting.Decision{Target: target}}
	task := &model.Task{Name: "launch task", Backend: "pi"}
	other := &model.Task{Name: "other task", Backend: "pi"}
	testutil.NoError(t, d.Add(task))
	testutil.NoError(t, d.Add(other))
	testutil.NoError(t, d.PutLaunchTelemetry(telemetry))
	testutil.NoError(t, d.PutLaunchAuth("pi", auth))
	testutil.NoError(t, d.PutLaunchDecision(task.ID, route))
	testutil.NoError(t, d.PutLaunchDecision(other.ID, route))
	testutil.NoError(t, d.SetMeta(task.ID, "unrelated", "key", "keep"))
	saved, err := d.LaunchTelemetry()
	testutil.NoError(t, err)
	testutil.DeepEqual(t, saved, telemetry)
	savedAuth, err := d.LaunchAuth("pi")
	testutil.NoError(t, err)
	testutil.DeepEqual(t, savedAuth, auth)
	wrongBackend, err := d.LaunchAuth("pi-alias")
	testutil.NoError(t, err)
	testutil.DeepEqual(t, wrongBackend, launchrouting.AuthSnapshot{})
	testutil.NoError(t, d.ClearLaunchDecision(task.ID))
	cleared, err := d.LaunchDecision(task.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, cleared.State, "")
	kept, err := d.LaunchDecision(other.ID)
	testutil.NoError(t, err)
	testutil.DeepEqual(t, kept, route)
	rows, err := d.ListMeta(task.ID, "unrelated")
	testutil.NoError(t, err)
	testutil.Equal(t, len(rows), 1)
	testutil.Equal(t, rows[0].Value, "keep")
	testutil.NoError(t, d.SetMeta(task.ID, LaunchRouteNamespace, launchRouteMetaKey, "{broken"))
	_, err = d.LaunchDecision(task.ID)
	testutil.True(t, err != nil)
	telemetry.Quotas[0].Windows[launchrouting.Weekly] = launchrouting.Observation{Percent: math.NaN()}
	testutil.True(t, d.PutLaunchTelemetry(telemetry) != nil)
	saved, err = d.LaunchTelemetry()
	testutil.NoError(t, err)
	testutil.Equal(t, saved.Quotas[0].Windows[launchrouting.Weekly].Percent, 78.0)
	route.Evidence = telemetry.Quotas
	testutil.True(t, d.PutLaunchDecision(other.ID, route) != nil)
	kept, err = d.LaunchDecision(other.ID)
	testutil.NoError(t, err)
	testutil.Equal(t, kept.State, "applied")
}
