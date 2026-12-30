package ingestion

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jscodelab/mybasics-expenses/internal/mail"
)

// shippedDefault captures the value featureEnabled carries in the source. It is
// read during package initialisation, before TestMain turns the flag on, so
// TestFeatureFlag_ShipsOff can assert on what actually gets deployed rather
// than on what the test run sets.
var shippedDefault = featureEnabled

// TestMain enables the feature for the package's test run. Almost every test
// here exercises what Sync does once ingestion is allowed to work, and with the
// flag off they would all be asserting on the same early return. The tests that
// cover the flag itself set it explicitly and restore it.
func TestMain(m *testing.M) {
	featureEnabled = true
	os.Exit(m.Run())
}

// withFeature sets the flag for one test and puts it back afterwards, so the
// order tests run in cannot leak a value from one into another.
func withFeature(t *testing.T, on bool) {
	t.Helper()
	previous := featureEnabled
	featureEnabled = on
	t.Cleanup(func() { featureEnabled = previous })
}

// TestFeatureFlag_ShipsOff is the guard that matters most: the feature must be
// off in the code that gets deployed. If someone flips the default while the
// endpoint is still unauthenticated, this fails and says why.
func TestFeatureFlag_ShipsOff(t *testing.T) {
	if shippedDefault {
		t.Fatal("featureEnabled must ship as false: /ingestion/sync is an " +
			"unauthenticated POST that writes movements and opens a real mailbox")
	}
}

func TestSync_DeclinesWhileTheFeatureIsOff(t *testing.T) {
	withFeature(t, false)

	svc, _ := newService(&fakeMovementRepo{}, []*mail.Message{
		msg(1, "<a@bank>", purchase("16.000,00", "CARULLA"), "Compraste"),
	}, baseConfig())

	result, err := svc.Sync(context.Background())
	if !errors.Is(err, ErrFeatureDisabled) {
		t.Fatalf("expected ErrFeatureDisabled, got %v", err)
	}
	if result != nil {
		t.Errorf("expected no result while the feature is off, got %+v", result)
	}
}

// TestSync_TouchesNothingWhileTheFeatureIsOff is the point of putting the gate
// in the service rather than in the handler: off has to mean no mailbox is
// contacted and no movement is written, not merely that the caller is told no.
func TestSync_TouchesNothingWhileTheFeatureIsOff(t *testing.T) {
	withFeature(t, false)

	repo := &fakeMovementRepo{}
	svc, client := newService(repo, []*mail.Message{
		msg(1, "<a@bank>", purchase("16.000,00", "CARULLA"), "Compraste"),
	}, baseConfig())

	if _, err := svc.Sync(context.Background()); !errors.Is(err, ErrFeatureDisabled) {
		t.Fatalf("expected ErrFeatureDisabled, got %v", err)
	}

	if client.captured.Mailbox != "" {
		t.Errorf("the mail client was called with %+v; it must not be reached at all", client.captured)
	}
	if len(repo.creates) != 0 {
		t.Errorf("wrote %d movements while the feature was off", len(repo.creates))
	}
	if len(repo.dupCalls) != 0 {
		t.Errorf("made %d duplicate checks while the feature was off", len(repo.dupCalls))
	}
}

// TestSync_WorksOnceTheFeatureIsOn pins the other half: the flag is the only
// thing standing between the service and its normal behaviour.
func TestSync_WorksOnceTheFeatureIsOn(t *testing.T) {
	withFeature(t, true)

	repo := &fakeMovementRepo{}
	svc, _ := newService(repo, []*mail.Message{
		msg(1, "<a@bank>", purchase("16.000,00", "CARULLA"), "Compraste"),
	}, baseConfig())

	result, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Saved != 1 {
		t.Errorf("Saved = %d, want 1", result.Saved)
	}
	if len(repo.creates) != 1 {
		t.Errorf("wrote %d movements, want 1", len(repo.creates))
	}
}

// --- sender guard -----------------------------------------------------------

func TestSync_RefusesWithoutAnyConfiguredSender(t *testing.T) {
	withFeature(t, true)

	cfg := baseConfig()
	cfg.FromEmails = nil

	repo := &fakeMovementRepo{}
	svc, client := newService(repo, []*mail.Message{
		msg(1, "<a@bank>", purchase("16.000,00", "CARULLA"), "Compraste"),
	}, cfg)

	_, err := svc.Sync(context.Background())
	if !errors.Is(err, ErrNoSenderConfigured) {
		t.Fatalf("expected ErrNoSenderConfigured, got %v", err)
	}
	// The whole point: an empty filter must not reach the mailbox, because an
	// empty substring matches every message there.
	if client.captured.Mailbox != "" {
		t.Errorf("the mail client was called with %+v; an empty sender list must not fetch", client.captured)
	}
	if len(repo.creates) != 0 {
		t.Errorf("wrote %d movements with no sender configured", len(repo.creates))
	}
}
