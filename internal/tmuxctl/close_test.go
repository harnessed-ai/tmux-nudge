package tmuxctl

import "testing"

func TestIsShell(t *testing.T) {
	for cmd, want := range map[string]bool{"zsh": true, "-zsh": true, "/bin/bash": true, "fish": true,
		"claude": false, "node": false, "vim": false, "": false} {
		if IsShell(cmd) != want {
			t.Errorf("IsShell(%q) = %v", cmd, !want)
		}
	}
}

func TestFindStopTargetPrefersRecordedPID(t *testing.T) {
	alive := func(pid int) bool { return pid == 42 || pid == 7 }
	got, ok := FindStopTarget(42, 7, "zsh", alive)
	if !ok || got.PID != 42 || got.Group || got.OwnsPane {
		t.Fatalf("got %+v %v", got, ok)
	}
	// The agent is the pane's own command.
	got, ok = FindStopTarget(7, 7, "claude", alive)
	if !ok || !got.OwnsPane {
		t.Fatalf("own command: got %+v %v", got, ok)
	}
	// Recorded pid is dead and the pane has none: nothing to stop.
	if _, ok := FindStopTarget(99, 0, "claude", alive); ok {
		t.Fatal("dead pid with no pane pid should find nothing")
	}
}
