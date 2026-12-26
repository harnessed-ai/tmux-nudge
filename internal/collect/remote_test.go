package collect

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/harnessed-ai/tmux-nudge/internal/tmuxctl"
)

func TestProblem(t *testing.T) {
	for msg, want := range map[string]struct {
		reason   string
		needsYou bool
	}{
		"root@nas: Permission denied (publickey,password).":        {"login needed", true},
		"Host key verification failed.":                            {"host key needs approval", true},
		"ssh: connect to host mini port 22: Connection refused":    {"connection refused", false},
		"ssh: connect to host mini port 22: Operation timed out":   {"unreachable", false},
		"ssh: Could not resolve hostname nope: nodename nor serv…": {"unknown host", false},
		"sh: tmux: not found":                                      {"tmux isn't installed there", false},
	} {
		reason, needsYou := Problem(errors.New(msg))
		if reason != want.reason || needsYou != want.needsYou {
			t.Errorf("%q → %q %v, want %q %v", msg, reason, needsYou, want.reason, want.needsYou)
		}
	}
}

// A host that refuses the login: the background poller reports it, backs off, and
// RetryNow makes it try again straight away.
func TestRemoteBacksOffAndRetries(t *testing.T) {
	// The "ssh" here is a script that always fails like a refused key; ssh's arguments
	// land in $0, $1 … and are ignored.
	r := &Remote{Label: "nas", Target: tmuxctl.SSH{Host: "nas",
		Cmd: []string{"/bin/sh", "-c", "echo 'nas: Permission denied (publickey).' >&2; exit 255"}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.Start(ctx)
	var re *RemoteError
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, err := r.Collect(ctx)
		if errors.As(err, &re) && !errors.Is(re.Err, ErrConnecting) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if re == nil {
		t.Fatal("no error reported")
	}
	if reason, needsYou := Problem(re); reason != "login needed" || !needsYou {
		t.Errorf("problem = %q %v", reason, needsYou)
	}
	if !re.RetryAt.After(time.Now()) {
		t.Error("a failing host should wait before its next try")
	}
	r.RetryNow()
	if _, err := r.Collect(ctx); !errors.Is(err, ErrConnecting) {
		t.Errorf("after RetryNow: %v, want connecting", err)
	}
}
