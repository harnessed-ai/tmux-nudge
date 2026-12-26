package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/harnessed-ai/tmux-nudge/internal/collect"
	"github.com/harnessed-ai/tmux-nudge/internal/tmuxctl"
)

// Other machines: @nudge-watch-machines lists ssh hosts ("mini tower", or "label=host" to
// show another name: "nas=root@10.0.0.5"). Each is read with `ssh host tmux
// list-panes …` over one shared connection.

// remoteMachines are the collectors for @nudge-watch-machines.
func remoteMachines() []*collect.Remote {
	o := tmuxctl.Options("@nudge-watch-machines", "@nudge-watch-ssh", "@nudge-watch-interval")
	interval := time.Second
	if d, err := time.ParseDuration(o["@nudge-watch-interval"]); err == nil && d > 0 {
		interval = d
	}
	var out []*collect.Remote
	for _, spec := range parseMachines(o["@nudge-watch-machines"]) {
		out = append(out, &collect.Remote{
			Label:    spec.label,
			Target:   tmuxctl.SSH{Host: spec.host, Cmd: sshCommand(o["@nudge-watch-ssh"])},
			Interval: interval,
		})
	}
	return out
}

type machineSpec struct{ label, host string }

// parseMachines reads "mini nas=root@10.0.0.5, tower": spaces or commas between
// entries, an optional label before "=".
func parseMachines(v string) []machineSpec {
	var out []machineSpec
	seen := map[string]bool{}
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' }) {
		label, host, ok := strings.Cut(f, "=")
		if !ok {
			host = label
			label = shortHost(host)
		}
		if host == "" || label == "" || seen[label] {
			continue
		}
		seen[label] = true
		out = append(out, machineSpec{label, host})
	}
	return out
}

// shortHost is a label for a bare host: "root@mini.local" → "mini".
func shortHost(h string) string {
	if i := strings.LastIndex(h, "@"); i >= 0 {
		h = h[i+1:]
	}
	if i := strings.IndexByte(h, '.'); i > 0 && !isIP(h) {
		h = h[:i]
	}
	return h
}

func isIP(h string) bool {
	return strings.Trim(h, "0123456789.") == "" || strings.Contains(h, ":")
}

// sshCommand is the ssh program: $NUDGE_WATCH_SSH, else @nudge-watch-ssh, else ssh.
func sshCommand(opt string) []string {
	if v := os.Getenv("NUDGE_WATCH_SSH"); v != "" {
		return strings.Fields(v)
	}
	if opt != "" {
		return strings.Fields(opt)
	}
	return nil
}

func runMachine(args []string) error {
	if len(args) == 0 {
		args = []string{"list"}
	}
	switch args[0] {
	case "list", "ls":
		return machineList()
	case "add":
		if len(args) < 2 {
			return errors.New("usage: nudge watch machine add <host> [label]")
		}
		label := ""
		if len(args) > 2 {
			label = args[2]
		}
		return machineAdd(args[1], label)
	}
	return fmt.Errorf("unknown machine command %q (add, list)", args[0])
}

func machineList() error {
	rs := remoteMachines()
	if len(rs) == 0 {
		fmt.Println("no other machines (add one: nudge watch machine add <host>)")
		return nil
	}
	for _, r := range rs {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		m, err := r.Collect(ctx)
		cancel()
		if err != nil {
			reason, needsYou := collect.Problem(err)
			if needsYou {
				reason += " (run: ssh " + r.Target.Host + ")"
			}
			fmt.Printf("%-12s %-28s %s\n", r.Label, r.Target.Host, reason)
			continue
		}
		agents := 0
		for _, p := range m.Panes() {
			if p.IsAgent() {
				agents++
			}
		}
		fmt.Printf("%-12s %-28s ok · %d sessions · %d agents\n", r.Label, r.Target.Host, len(m.Sessions), agents)
	}
	return nil
}

// machineAdd sets up a host for the overview: a login (it may ask for a password or key
// passphrase, and leaves a shared connection behind), a check for tmux and jq there,
// the shared agent hook installed and registered with the agent CLIs it finds, and the
// host added to @nudge-watch-machines for this tmux server.
func machineAdd(host, label string) error {
	if label == "" {
		label = shortHost(host)
	}
	ssh := tmuxctl.SSH{Host: host, Cmd: sshCommand(tmuxctl.GlobalOption("@nudge-watch-ssh", ""))}
	fmt.Printf("→ logging in to %s\n", host)
	if err := interactive(ssh.Command("true", false)); err != nil {
		return fmt.Errorf("ssh %s: %w", host, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	have, _ := ssh.Sh(ctx, `for c in tmux jq; do command -v "$c" >/dev/null 2>&1 && echo "$c"; done`)
	var missing []string
	for _, c := range []string{"tmux", "jq"} {
		if !strings.Contains(have, c) {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s needs %s installed first", host, strings.Join(missing, " and "))
	}
	fmt.Println("✓ tmux and jq are there")

	script, err := installScript()
	if err != nil {
		return err
	}
	out, err := ssh.Sh(ctx, script)
	fmt.Print(indent(out))
	if err != nil {
		return fmt.Errorf("installing the agent hook on %s: %w", host, err)
	}
	fmt.Println("✓ agent hook installed there")

	spec := label + "=" + host
	if label == shortHost(host) {
		spec = host
	}
	cur := tmuxctl.GlobalOption("@nudge-watch-machines", "")
	for _, m := range parseMachines(cur) {
		if m.label == label {
			fmt.Printf("✓ %s is already in @nudge-watch-machines\n", label)
			return nil
		}
	}
	next := strings.TrimSpace(cur + " " + spec)
	if _, err := tmuxctl.Run("set-option", "-g", "@nudge-watch-machines", next); err == nil {
		fmt.Printf("✓ showing %s in the overview now\n", label)
	}
	fmt.Printf("\nTo keep it after a restart, put this in your tmux.conf (before tmux-nudge loads):\n\n    set -g @nudge-watch-machines '%s'\n", next)
	return nil
}

// installScript copies the shared hook files to the host (base64 in the script itself,
// so it needs nothing but sh) and runs the installer there.
func installScript() (string, error) {
	dir, err := scriptsDir()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(`set -e
d="${XDG_DATA_HOME:-$HOME/.local/share}/harnessed-ai/installer"; mkdir -p "$d"
if printf '' | base64 --decode >/dev/null 2>&1; then dec="base64 --decode"; else dec="base64 -D"; fi
`)
	for _, f := range []string{"agent-hook.sh", "install-hooks.sh", "uninstall-hooks.sh", "agent-hook-opencode.js"} {
		data, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "printf '%%s' '%s' | $dec > \"$d/%s\"\n", base64.StdEncoding.EncodeToString(data), f)
	}
	b.WriteString(`chmod +x "$d"/*.sh
bash "$d/install-hooks.sh"
`)
	return b.String(), nil
}

// scriptsDir is the plugin's scripts/ folder, next to the bin/ this binary runs from.
func scriptsDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	dir := filepath.Join(filepath.Dir(filepath.Dir(exe)), "scripts")
	if _, err := os.Stat(filepath.Join(dir, "agent-hook.sh")); err != nil {
		return "", fmt.Errorf("can't find the plugin's scripts next to %s", exe)
	}
	return dir, nil
}

func interactive(args []string) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func indent(s string) string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return ""
	}
	return "    " + strings.ReplaceAll(s, "\n", "\n    ") + "\n"
}
