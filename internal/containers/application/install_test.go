package application_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/application"
	"github.com/DevWolk/garminctl/internal/ship/lifecycle"
)

// Old backups are the way back of an update that failed, so only an accepted
// one removes them.
func TestInstallRemovesOldBackupsOnlyAfterAnAcceptedHandoff(t *testing.T) {
	t.Parallel()

	refused := errors.New("installer refused")

	for _, tc := range []struct {
		name   string
		commit error
		want   []string
	}{
		{"accepted", nil, []string{"verifying", "backing-up", "backup", "handoff", handoffEventStop, handoffEventCommit, "prune"}},
		{"refused", refused, []string{"verifying", "backing-up", "backup", "handoff", handoffEventStop, handoffEventCommit}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var events []string

			record := func(name string) { events = append(events, name) }
			inventory, packages, request := preflightFixture()
			install := application.New(application.Ports{
				Inventory: inventory, Packages: packages, Maintenance: new(lifecycle.Gate).TryMaintenance,
				Snapshots: dataSnapshotStore{create: func(context.Context, application.PreflightInfo) (*application.DataSnapshot, error) {
					record("backup")

					return &application.DataSnapshot{ID: strings.Repeat("e", 64), Directory: "/private/backup", Files: 2, Bytes: 20}, nil
				}},
				Installer: handoffInstaller{prepare: func(context.Context, application.InstallationInput) (application.PendingInstallation, error) {
					return pendingInstallation{commit: func(context.Context) error { record(handoffEventCommit); return tc.commit }, close: func() error { return nil }}, nil
				}},
				StopOwned: func(context.Context) error { record(handoffEventStop); return nil },
				Prune:     func(context.Context) { record("prune") },
			}).Install

			result, err := install.Run(t.Context(), request, application.InstallConsent{Confirmed: true, EditsResolved: true}, record)
			if result == nil || !errors.Is(err, tc.commit) || !slices.Equal(events, tc.want) {
				t.Fatalf("result=%+v error=%v events=%v, want %v", result, err, events, tc.want)
			}
		})
	}
}

// A forgotten port must not surface after the package is committed.
func TestInstallWithoutPruneStopsBeforeAnyStep(t *testing.T) {
	t.Parallel()

	inventory, packages, request := preflightFixture()
	install := application.New(application.Ports{Inventory: inventory, Packages: packages}).Install

	var phases []string

	result, err := install.Run(t.Context(), request, application.InstallConsent{Confirmed: true, EditsResolved: true}, func(phase string) { phases = append(phases, phase) })
	if result != nil || err == nil || len(phases) != 0 {
		t.Fatalf("result=%+v error=%v phases=%v", result, err, phases)
	}
}
