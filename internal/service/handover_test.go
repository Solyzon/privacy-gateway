package service

import (
	"errors"
	"os"
	"testing"
)

func TestOnlyOneInstallRunsAndItsStateDiesWithIt(t *testing.T) {
	s := Service{Home: t.TempDir(), Version: "0.0.2"}
	release, err := s.hold()
	if err != nil {
		t.Fatal(err)
	}
	s.marker("update")(PhaseSwitch)
	if got := s.Transition(); got == nil || got.Kind != "update" || got.Phase != PhaseSwitch || got.Version != "0.0.2" {
		t.Fatal("état invisible :", got)
	}
	if _, err := s.hold(); !errors.Is(err, ErrBusy) {
		t.Fatal("deux installations en même temps :", err)
	}
	if err := s.Uninstall(); !errors.Is(err, ErrBusy) {
		t.Fatal("désinstallation défaite par la mise à jour en cours :", err)
	}
	left, err := os.ReadFile(s.transitionFile())
	if err != nil {
		t.Fatal(err)
	}
	release()
	os.WriteFile(s.transitionFile(), left, 0o600)
	if got := s.Transition(); got != nil {
		t.Fatal("une installation tuée reste annoncée en cours :", *got)
	}
	again, err := s.hold()
	if err != nil {
		t.Fatal("le verrou survit à l'installation :", err)
	}
	again()
}
