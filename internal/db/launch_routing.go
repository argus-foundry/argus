package db

import (
	"encoding/json"

	"github.com/argus-foundry/argus/internal/launchrouting"
)

const launchTelemetryKey = "internal.launch_routing.telemetry"
const launchAuthPrefix = "internal.launch_routing.auth."

// LaunchRouteNamespace is reserved to the PTY owner. Task metadata clients
// can read this provenance but must not assert or alter an applied route.
const LaunchRouteNamespace = "argus.launch_routing"
const launchRouteMetaKey = "last_launch"

func (d *DB) PutLaunchTelemetry(snapshot launchrouting.Telemetry) error {
	return putLaunchCache(d, launchTelemetryKey, snapshot)
}

func (d *DB) LaunchTelemetry() (launchrouting.Telemetry, error) {
	return readLaunchCache[launchrouting.Telemetry](d, launchTelemetryKey)
}

func (d *DB) PutLaunchAuth(backend string, snapshot launchrouting.AuthSnapshot) error {
	return putLaunchCache(d, launchAuthPrefix+backend, snapshot)
}

func (d *DB) LaunchAuth(backend string) (launchrouting.AuthSnapshot, error) {
	return readLaunchCache[launchrouting.AuthSnapshot](d, launchAuthPrefix+backend)
}

func putLaunchCache(d *DB, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return d.SetConfigValue(key, string(b))
}

func readLaunchCache[T any](d *DB, key string) (T, error) {
	var v T
	raw, err := d.GetConfigValue(key)
	if err == nil && raw != "" {
		err = json.Unmarshal([]byte(raw), &v)
	}
	return v, err
}

func (d *DB) PutLaunchDecision(taskID string, route launchrouting.Projection) error {
	b, err := json.Marshal(route)
	if err != nil {
		return err
	}
	return d.SetMeta(taskID, LaunchRouteNamespace, launchRouteMetaKey, string(b))
}

func (d *DB) LaunchDecision(taskID string) (route launchrouting.Projection, err error) {
	rows, err := d.ListMeta(taskID, LaunchRouteNamespace)
	if err != nil {
		return route, err
	}
	for _, entry := range rows {
		if entry.Key == launchRouteMetaKey {
			err = json.Unmarshal([]byte(entry.Value), &route)
			return route, err
		}
	}
	return route, nil
}

func (d *DB) ClearLaunchDecision(taskID string) error {
	_, err := d.DeleteMetaNamespaceForTask(taskID, LaunchRouteNamespace)
	return err
}
