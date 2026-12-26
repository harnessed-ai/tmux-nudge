package collect

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/harnessed-ai/tmux-nudge/internal/model"
	"github.com/harnessed-ai/tmux-nudge/internal/tmuxctl"
)

// ErrConnecting is a remote machine's state before its first answer.
var ErrConnecting = errors.New("connecting…")

// Remote reads a tmux server on another machine over ssh: the same one list-panes call
// as Local. Started (Start), it polls in its own goroutine, so a slow or unreachable host
// never holds up the overview; Collect returns its latest snapshot. Failures are retried
// with a growing delay (1s, 2s, 4s … up to MaxBackoff); RetryNow skips the wait.
// Unstarted, Collect polls once, for the one-shot CLI commands.
type Remote struct {
	Label  string
	Target tmuxctl.SSH
	// Interval between polls while the host answers. Default 1s.
	Interval time.Duration
	// MaxBackoff caps the wait between retries of a failing host. Default 2 minutes.
	MaxBackoff time.Duration

	mu       sync.Mutex
	started  bool
	last     *model.Machine // last good snapshot
	lastSeen time.Time
	err      error
	retryAt  time.Time
	delay    time.Duration
	wake     chan struct{}
}

func (r *Remote) Name() string { return r.Label }

// Start polls in the background until ctx ends.
func (r *Remote) Start(ctx context.Context) {
	r.mu.Lock()
	if r.started {
		r.mu.Unlock()
		return
	}
	r.started, r.err, r.wake = true, ErrConnecting, make(chan struct{}, 1)
	r.mu.Unlock()
	go r.loop(ctx)
}

func (r *Remote) loop(ctx context.Context) {
	for {
		m, err := r.poll(ctx)
		r.mu.Lock()
		wait := r.interval()
		if err != nil {
			r.err = err
			r.delay = min(max(time.Second, r.delay*2), r.maxBackoff())
			wait = r.delay
		} else {
			r.last, r.lastSeen, r.err, r.delay = m, m.LastSeen, nil, 0
		}
		r.retryAt = time.Now().Add(wait)
		r.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		case <-time.After(wait):
		}
	}
}

// RetryNow ends the current wait, so the next poll happens straight away.
func (r *Remote) RetryNow() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.delay = 0
	if r.err != nil && r.err != ErrConnecting {
		r.err = ErrConnecting
	}
	if r.wake != nil {
		select {
		case r.wake <- struct{}{}:
		default:
		}
	}
}

// Collect returns the latest snapshot (a copy of the last good tree, with Err and
// LastSeen set when the host isn't answering). Unstarted, it polls once.
func (r *Remote) Collect(ctx context.Context) (*model.Machine, error) {
	r.mu.Lock()
	started := r.started
	r.mu.Unlock()
	if !started {
		return r.poll(ctx)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return nil, &RemoteError{Err: r.err, RetryAt: r.retryAt, LastSeen: r.lastSeen, Last: copyMachine(r.last)}
	}
	return copyMachine(r.last), nil
}

// copyMachine is a shallow copy, so the overview can mark it (Err, LastSeen) without
// touching the snapshot the poller holds.
func copyMachine(m *model.Machine) *model.Machine {
	if m == nil {
		return nil
	}
	c := *m
	return &c
}

func (r *Remote) poll(ctx context.Context) (*model.Machine, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := r.Target.Tmux(ctx, "list-panes", "-a", "-F", Format)
	if err != nil && tmuxctl.IsNoServer(err) {
		out, err = "", nil // reachable, but no tmux server running there: nothing to show
	}
	if err != nil {
		return nil, err
	}
	m, err := Parse([]byte(out), r.Label, false)
	if err != nil {
		return nil, err
	}
	m.Host = r.Target.Host
	return m, nil
}

func (r *Remote) interval() time.Duration {
	if r.Interval > 0 {
		return r.Interval
	}
	return time.Second
}

func (r *Remote) maxBackoff() time.Duration {
	if r.MaxBackoff > 0 {
		return r.MaxBackoff
	}
	return 2 * time.Minute
}

// RemoteError is a remote machine that isn't answering: why, when the next try is, and
// the last tree it reported (shown dimmed meanwhile).
type RemoteError struct {
	Err      error
	RetryAt  time.Time
	LastSeen time.Time
	Last     *model.Machine
}

func (e *RemoteError) Error() string { return e.Err.Error() }
func (e *RemoteError) Unwrap() error { return e.Err }

// Problem says, in a few words, why a machine isn't answering, and whether you can fix
// it from the overview (a login or host key that needs answering: press R).
func Problem(err error) (reason string, needsYou bool) {
	if err == nil {
		return "", false
	}
	if errors.Is(err, ErrConnecting) {
		return "connecting…", false
	}
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "permission denied"), strings.Contains(s, "passphrase"),
		strings.Contains(s, "authentication"):
		return "login needed", true
	case strings.Contains(s, "host key verification failed"), strings.Contains(s, "host identification has changed"),
		strings.Contains(s, "authenticity of host"):
		return "host key needs approval", true
	case strings.Contains(s, "could not resolve hostname"), strings.Contains(s, "nodename nor servname"):
		return "unknown host", false
	case strings.Contains(s, "connection refused"):
		return "connection refused", false
	case strings.Contains(s, "timed out"), strings.Contains(s, "no route to host"),
		strings.Contains(s, "network is unreachable"), strings.Contains(s, "host is down"):
		return "unreachable", false
	case strings.Contains(s, "tmux: not found"), strings.Contains(s, "tmux: command not found"),
		strings.Contains(s, "exec: tmux"):
		return "tmux isn't installed there", false
	case errors.Is(err, context.DeadlineExceeded):
		return "not answering", false
	}
	first, _, _ := strings.Cut(strings.TrimSpace(err.Error()), "\n")
	if len(first) > 60 {
		first = first[:59] + "…"
	}
	return first, false
}
