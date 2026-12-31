package apps

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/device"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
	"github.com/DevWolk/garminctl/internal/ship/watchsession"
)

func TestRestoreRegistryPreservesBytesAndRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	d, original, _ := registryFixture(t)
	sess := watchsession.New(d)
	action := RestoreRegistryAction{backups(t)}

	if _, err := (VisibilityAction{backups(t)}).Run(t.Context(), sess, "activity:"+fixtureWalkID, true); err != nil {
		t.Fatal(err)
	}

	waiting, err := sess.ReadFile(t.Context(), PathAppsIn)
	if err != nil {
		t.Fatal(err)
	}

	backup, err := action.Run(t.Context(), sess, "saved.bin", original)
	if err != nil {
		t.Fatal(err)
	}

	assertRegistryBytes(t, filepath.Join(filepath.Dir(backup), "IN.BIN"), waiting)

	pending, err := sess.ReadFile(t.Context(), PathAppsIn)
	if err != nil || !bytes.Equal(pending, original) {
		t.Fatalf("restored registry differs: %v", err)
	}

	if _, err := action.Run(t.Context(), sess, "broken.bin", []byte{0xff}); err == nil || !strings.HasPrefix(err.Error(), "broken.bin is not an app registry: ") {
		t.Fatalf("invalid registry error=%v", err)
	}

	if d.writes != 2 {
		t.Fatalf("invalid input reached the device: writes=%d", d.writes)
	}

	pending, err = sess.ReadFile(t.Context(), PathAppsIn)
	if err != nil || !bytes.Equal(pending, original) {
		t.Fatalf("invalid input replaced the pending registry: %v", err)
	}

	d.fail = errors.New("synthetic registry write failure")
	if _, err := action.Run(t.Context(), sess, "saved.bin", original); !errors.Is(err, d.fail) {
		t.Fatalf("restore lost the transport error: %v", err)
	}
}

// A restore does not build on what waits, so it takes the place of either layout.
func TestARestoreReplacesARequestLayout(t *testing.T) {
	t.Parallel()

	d, original, _ := registryFixture(t)
	sess, copies := watchsession.New(d), backups(t)

	if _, err := (ArrangeAction{copies}).Run(t.Context(), sess, Arrangement{Kind: "activity", Favourite: []string{fixtureWalkID}, Layout: LayoutRequest}); err != nil {
		t.Fatal(err)
	}

	waiting, err := sess.ReadFile(t.Context(), PathAppsIn)
	if err != nil {
		t.Fatal(err)
	}

	backup, err := (RestoreRegistryAction{copies}).Run(t.Context(), sess, "saved.bin", original)
	if err != nil {
		t.Fatal(err)
	}

	assertRegistryBytes(t, filepath.Join(filepath.Dir(backup), "IN.BIN"), waiting)

	if pending, err := sess.ReadFile(t.Context(), PathAppsIn); err != nil || !bytes.Equal(pending, original) {
		t.Fatalf("restored registry differs: %v", err)
	}
}

func TestABrokenQueueTakesNoChange(t *testing.T) {
	t.Parallel()

	d, _, _ := registryFixture(t)
	sess := watchsession.New(d)
	broken := []byte{0x1a, 0xff}

	if err := sess.WriteFile(t.Context(), PathAppsIn, broken); err != nil {
		t.Fatal(err)
	}

	_, hide := (VisibilityAction{}).Run(t.Context(), sess, "activity:"+fixtureWalk, true)
	_, arrange := (ArrangeAction{}).Run(t.Context(), sess, Arrangement{Kind: kindActivity, Order: []string{fixtureWalk}})
	_, list := (PendingRegistryAction{}).Run(t.Context(), sess)

	for action, err := range map[string]error{"hide": hide, "arrange": arrange, "list": list} {
		if !errors.Is(err, ErrUnreadableQueue) || refusal.KindOf(err) != refusal.Conflict {
			t.Errorf("%s: %v", action, err)
		}
	}

	if now, err := sess.ReadFile(t.Context(), PathAppsIn); err != nil || !bytes.Equal(now, broken) {
		t.Errorf("IN.BIN = %x, %v", now, err)
	}
}

func TestCancelRegistryPreservesTheCurrentOne(t *testing.T) {
	t.Parallel()

	d, original, _ := registryFixture(t)

	sess := watchsession.New(d)
	if err := d.Device.Write(t.Context(), PathAppsIn, original); err != nil {
		t.Fatal(err)
	}

	action := CancelRegistryAction{}
	if err := action.Run(t.Context(), sess); err != nil {
		t.Fatal(err)
	}

	if _, err := sess.ReadFile(t.Context(), PathAppsIn); !errors.Is(err, device.ErrNotFound) {
		t.Fatalf("pending registry survived cancellation: %v", err)
	}

	if err := action.Run(t.Context(), sess); refusal.KindOf(err) != refusal.Missing {
		t.Fatalf("cancel without a queue = %v", err)
	}

	current, err := sess.ReadFile(t.Context(), PathAppsConfig)
	if err != nil || !bytes.Equal(current, original) {
		t.Fatalf("cancel modified the current registry: %v", err)
	}
}
