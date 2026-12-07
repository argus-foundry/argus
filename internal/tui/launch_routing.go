package tui

import (
	"context"
	"time"

	"github.com/argus-foundry/argus/internal/agent"
	"github.com/argus-foundry/argus/internal/db"
	"github.com/argus-foundry/argus/internal/launchrouting"
	"github.com/argus-foundry/argus/internal/model"
	"github.com/argus-foundry/argus/internal/uxlog"
)

type launchPreviewReader interface {
	LaunchPreview(context.Context, *model.Task) (launchrouting.Projection, error)
}

type taskLaunchReader interface {
	TaskLaunchRoute(context.Context, string) (launchrouting.Projection, error)
}

type launchPreviewKey struct{ project, backend, account, archetype, profile string }

func (a *App) refreshLaunchPreview(f *NewTaskForm) {
	t := f.Task()
	key := launchPreviewKey{t.Project, t.Backend, t.Account, t.Archetype, t.Profile}
	if f.projectStep || f.coordinatorRouting || t.Model != "" {
		f.launchPreview = ""
		f.launchPreviewKey = nil
		return
	}
	if f.launchPreviewKey != nil && *f.launchPreviewKey == key {
		return
	}
	f.launchPreviewKey = &key
	f.launchPreview = ""
	var read func(context.Context) (launchrouting.Projection, error)
	switch store := a.db.(type) {
	case *db.DB:
		cfg := store.Config()
		if len(cfg.LaunchRouting.Policies) == 0 {
			return
		}
		read = func(context.Context) (launchrouting.Projection, error) {
			return agent.PreviewLaunchRoute(store, t, cfg, time.Now())
		}
	case launchPreviewReader:
		read = func(ctx context.Context) (launchrouting.Projection, error) { return store.LaunchPreview(ctx, t) }
	default:
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		p, err := read(ctx)
		uxlog.Log("[launch-routing] preview backend=%q state=%s err=%v", t.Backend, p.State, err)
		if err == nil && p.State == "" {
			return
		}
		msg := "Routing preview unavailable"
		if err == nil {
			msg = "Would launch: " + launchrouting.Summary(p)
		}
		a.tapp.QueueUpdateDraw(func() {
			if a.newTaskForm == f && f.launchPreviewKey == &key {
				f.launchPreview = msg
			}
		})
	}()
}

func (a *App) refreshLaunchPolicySettings() {
	var read func(context.Context) ([]launchrouting.PolicyStatus, error)
	switch store := a.db.(type) {
	case *db.DB:
		cfg := store.Config()
		if len(cfg.LaunchRouting.Policies) == 0 {
			a.settings.launchPolicies = nil
			a.settings.rebuildRows()
			return
		}
		read = func(context.Context) ([]launchrouting.PolicyStatus, error) {
			return agent.LaunchPolicyStatuses(store, cfg, time.Now()), nil
		}
	case interface {
		LaunchPolicyStatuses(context.Context) ([]launchrouting.PolicyStatus, error)
	}:
		read = store.LaunchPolicyStatuses
	default:
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		rows, err := read(ctx)
		uxlog.Log("[launch-routing] settings policies=%d err=%v", len(rows), err)
		if err == nil {
			a.tapp.QueueUpdateDraw(func() {
				a.settings.launchPolicies = rows
				a.settings.rebuildRows()
			})
		}
	}()
}

func (a *App) showTaskLaunchRoute(task *model.Task) {
	selected := *task
	var read func(context.Context) (launchrouting.Projection, error)
	switch store := a.db.(type) {
	case *db.DB:
		read = func(context.Context) (launchrouting.Projection, error) {
			return agent.AppliedLaunchRoute(store, &selected)
		}
	case taskLaunchReader:
		read = func(ctx context.Context) (launchrouting.Projection, error) {
			return store.TaskLaunchRoute(ctx, selected.ID)
		}
	default:
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		p, err := read(ctx)
		uxlog.Log("[launch-routing] task=%s state=%s err=%v", selected.ID, p.State, err)
		if err != nil || p.State != "applied" {
			return
		}
		msg := "Launched with: " + launchrouting.Summary(p)
		if p.ObservedModel != "" {
			msg += " · observed: " + p.ObservedModel
		}
		a.tapp.QueueUpdateDraw(func() {
			if a.agentState.TaskID == selected.ID && (a.mode == modeAgent || a.tasksRailViewing) {
				a.statusbar.SetInfo(msg)
			}
		})
	}()
}
