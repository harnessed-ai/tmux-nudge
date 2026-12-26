package tmuxctl

import (
	"os/exec"
	"strings"
	"testing"
)

func TestShellJoinRoundTrips(t *testing.T) {
	args := []string{"list-panes", "-F", "#{pane_id}\x1f#{@agent_state}", "it's", ";", "a b", "$HOME", ""}
	out, err := exec.Command("/bin/sh", "-c", "set -- "+ShellJoin(args)+`; for a in "$@"; do printf '[%s]' "$a"; done`).Output()
	if err != nil {
		t.Fatal(err)
	}
	want := "[" + strings.Join(args, "][") + "]"
	if string(out) != want {
		t.Errorf("got %q\nwant %q", out, want)
	}
}

func TestIsNoServer(t *testing.T) {
	if !IsNoServer(&Error{Stderr: "no server running on /tmp/tmux-501/default"}) {
		t.Error("no server running")
	}
	if IsNoServer(&Error{Stderr: "Permission denied (publickey)."}) {
		t.Error("auth failure is not 'no server'")
	}
}
