#!/usr/bin/env python3
"""Record the overview popup's demo: drive a real tmux client on a pty, emulate its screen with
pyte (so the popup overlay is captured exactly), and draw frames with a Nerd Font.

    python3 -m venv .venv && .venv/bin/pip install pyte pillow
    .venv/bin/python demo/record.py            # → docs/overview.gif, docs/overview.png

Runs on an isolated tmux server (-L nudge-watch-demo); never touches your own.
Glyphs missing from the main font (e.g. ⌬) fall back to FALLBACK_FONTS, the way a
terminal would; that needs fonttools (.venv/bin/pip install fonttools).
"""
import os
import pty
import shutil
import struct
import subprocess
import sys
import tempfile
import threading
import time
import fcntl
import termios

import pyte
from fontTools.ttLib import TTFont
from PIL import Image, ImageDraw, ImageFont

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SOCK = "nudge-watch-demo"
COLS, ROWS = 136, 32
FPS = 10
FONT_DIR = os.path.expanduser("~/Library/Fonts")
FONT = os.environ.get("DEMO_FONT", os.path.join(FONT_DIR, "MesloLGMDZNerdFontMono-Regular.ttf"))
FONT_BOLD = os.environ.get("DEMO_FONT_BOLD", os.path.join(FONT_DIR, "MesloLGMDZNerdFontMono-Bold.ttf"))
FONT_SIZE = 15
FALLBACK_FONTS = [
    "/System/Library/Fonts/Apple Symbols.ttf",
    "/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
]

BG, FG = (30, 33, 39), (200, 204, 212)
ANSI = {  # pyte names for the 16 basic colours
    "black": (40, 44, 52), "red": (224, 108, 117), "green": (152, 195, 121),
    "brown": (229, 192, 123), "yellow": (229, 192, 123), "blue": (97, 175, 239),
    "magenta": (198, 120, 221), "cyan": (86, 182, 194), "white": (200, 204, 212),
    "brightblack": (92, 99, 112), "brightred": (224, 108, 117), "brightgreen": (152, 195, 121),
    "brightbrown": (229, 192, 123), "brightyellow": (229, 192, 123), "brightblue": (97, 175, 239),
    "brightmagenta": (198, 120, 221), "brightcyan": (86, 182, 194), "brightwhite": (255, 255, 255),
}


def tmux(*args, check=True):
    return subprocess.run(["tmux", "-L", SOCK, *args], check=check,
                          capture_output=True, text=True).stdout.strip()


def color(c, default):
    if c == "default":
        return default
    if c in ANSI:
        return ANSI[c]
    if len(c) == 6:
        try:
            return tuple(int(c[i:i + 2], 16) for i in (0, 2, 4))
        except ValueError:
            pass
    return default


class Screen(pyte.Screen):
    """pyte screen that tolerates the private queries tmux sends to its terminal."""

    def report_device_status(self, *args, **kwargs):
        pass

    def report_device_attributes(self, *args, **kwargs):
        pass

    def select_graphic_rendition(self, *attrs, private=False):
        if not private:
            super().select_graphic_rendition(*attrs)


class Recorder:
    def __init__(self):
        self.screen = Screen(COLS, ROWS)
        self.stream = pyte.ByteStream(self.screen)
        self.lock = threading.Lock()
        self.font = ImageFont.truetype(FONT, FONT_SIZE)
        self.bold = ImageFont.truetype(FONT_BOLD, FONT_SIZE)
        self.cmap = set(TTFont(FONT, lazy=True).getBestCmap())
        self.fallbacks = [(ImageFont.truetype(f, FONT_SIZE + 3), set(TTFont(f, lazy=True).getBestCmap()))
                          for f in FALLBACK_FONTS if os.path.exists(f)]
        self.bright = []  # per frame: is the blocked ● in its lit (not breathing-dim) phase
        self.cw = round(self.font.getlength("M"))
        asc, desc = self.font.getmetrics()
        self.ch = asc + desc + 2
        self.frames = []

    def attach(self):
        pid, fd = pty.fork()
        if pid == 0:
            os.environ["TERM"] = "xterm-256color"
            os.execvp("tmux", ["tmux", "-L", SOCK, "attach", "-t", "main"])
        fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", ROWS, COLS, 0, 0))
        self.fd = fd
        threading.Thread(target=self._read, daemon=True).start()

    def _read(self):
        while True:
            try:
                data = os.read(self.fd, 65536)
            except OSError:
                return
            if not data:
                return
            with self.lock:
                try:
                    self.stream.feed(data)
                except Exception as e:  # an exotic sequence must not kill the recording
                    print("pyte:", e, file=sys.stderr)

    def keys(self, b):
        os.write(self.fd, b)

    def hold(self, seconds):
        for _ in range(max(1, round(seconds * FPS))):
            time.sleep(1 / FPS)
            self.frames.append(self.render())
            self.bright.append(self.lit("e2e-suite", "●", "ffaf00"))

    def lit(self, label, glyph, fg):
        """Is `glyph` drawn in colour `fg` on the screen row containing `label`?"""
        with self.lock:
            for y in range(ROWS):
                row = [self.screen.buffer[y][x] for x in range(COLS)]
                if label in "".join(c.data for c in row):
                    return any(c.data == glyph and c.fg == fg for c in row)
        return False

    def glyph_font(self, s, bold):
        if all(ord(c) in self.cmap for c in s):
            return self.bold if bold else self.font
        for font, cmap in self.fallbacks:
            if all(ord(c) in cmap for c in s):
                return font
        return self.font

    def render(self):
        pad, bar = 18, 30
        w, h = COLS * self.cw + 2 * pad, ROWS * self.ch + 2 * pad + bar
        img = Image.new("RGB", (w, h), (20, 22, 26))
        d = ImageDraw.Draw(img)
        d.rounded_rectangle([0, 0, w - 1, h - 1], radius=12, fill=BG)
        for i, c in enumerate([(255, 95, 86), (255, 189, 46), (39, 201, 63)]):
            d.ellipse([pad + i * 20, 10, pad + i * 20 + 12, 22], fill=c)
        with self.lock:
            buf = [[self.screen.buffer[y][x] for x in range(COLS)] for y in range(ROWS)]
        for y, line in enumerate(buf):
            for x, ch in enumerate(line):
                fg, bg = color(ch.fg, FG), color(ch.bg, BG)
                if ch.reverse:
                    fg, bg = bg, fg
                px, py = pad + x * self.cw, bar + pad + y * self.ch
                if bg != BG:
                    d.rectangle([px, py, px + self.cw - 1, py + self.ch - 1], fill=bg)
                if ch.data.strip():
                    d.text((px, py + 1), ch.data, font=self.glyph_font(ch.data, ch.bold), fill=fg)
        return img


def scene():
    """Isolated server: three windows of fake agents with @agent_* state."""
    tmux("kill-server", check=False)
    conf = os.path.join(ROOT, "demo", "tmux.conf")
    fake = os.path.join(ROOT, "demo", "fake-agent.sh")
    subprocess.run(["tmux", "-L", SOCK, "-f", conf, "new-session", "-d", "-s", "main",
                    "-x", str(COLS), "-y", str(ROWS), "-n", "api",
                    fake, "fix the flaky login test",
                    "Reading src/auth/login.ts", "Found a race in session refresh", "Editing login.ts…"], check=True)
    tmux("split-window", "-h", "-t", "main:api", fake, "refactor auth middleware",
         "Mapping call sites (14)", "Extracting verifyToken()…")
    tmux("new-window", "-d", "-t", "main", "-n", "web", fake, "review PR #42",
         "3 files changed", "Left 2 suggestions", "Done.")
    tmux("split-window", "-h", "-t", "main:web", fake, "make the e2e suite pass",
         "Running npm test", "2 failures in checkout.spec.ts…")
    tmux("new-session", "-d", "-s", "ops", "-n", "infra", "-x", str(COLS), "-y", str(ROWS),
         fake, "write a haiku about tmux",
         "Panes like paper doors", "each one a quiet room", "the prefix opens all")
    tmux("split-window", "-h", "-t", "ops:infra")
    now = int(time.time())

    def agent(target, tool, state, name, since, activity=""):
        pid = tmux("display-message", "-p", "-t", target, "#{pane_id}")
        for k, v in [("@agent_tool", tool), ("@agent_state", state), ("@agent_name", name),
                     ("@agent_state_since", str(now - since)), ("@agent_activity", activity)]:
            if v:
                tmux("set-option", "-p", "-t", pid, k, v)
        return pid

    panes = {
        "login": agent("main:api.1", "claude", "working", "fix-login", 95, "Edit: login.ts"),
        "auth": agent("main:api.2", "kiro", "working", "refactor-auth", 40, "Grep: verifyToken"),
        "review": agent("main:web.1", "codex", "done", "review-pr-42", 300),
        "e2e": agent("main:web.2", "claude", "working", "e2e-suite", 12, "Bash: npm test"),
        "haiku": agent("ops:infra.1", "opencode", "idle", "haiku", 9 * 3600),
    }
    tmux("select-window", "-t", "main:api")
    tmux("select-pane", "-t", panes["login"])
    return panes


def main():
    if not shutil.which("tmux") or not shutil.which("ffmpeg"):
        sys.exit("needs tmux and ffmpeg")
    subprocess.run([os.path.join(ROOT, "scripts", "install-watch.sh")], check=True)
    panes = scene()
    rec = Recorder()
    rec.attach()
    time.sleep(1.0)

    rec.hold(1.2)                                   # the session, before
    rec.keys(b"\x02a"); rec.hold(2.4)               # prefix+a: overview, waves animating
    rec.keys(b"k"); rec.hold(1.8)                   # a window row: its layout
    rec.keys(b"j"); rec.hold(0.4)
    tmux("set-option", "-p", "-t", panes["e2e"], "@agent_state", "blocked")
    tmux("set-option", "-p", "-t", panes["e2e"], "@agent_activity", "Bash: rm -rf dist")
    tmux("set-option", "-p", "-t", panes["e2e"], "@agent_state_since", str(int(time.time())))
    start = len(rec.frames)
    rec.hold(2.0)                                   # an agent asks for permission
    lit = [i for i in range(start, len(rec.frames)) if rec.bright[i]]
    still = rec.frames[lit[-1] if lit else -1]
    rec.keys(b"n"); rec.hold(0.9)                   # next pane that needs you
    rec.keys(b"n"); rec.hold(1.1)
    rec.keys(b"\r"); rec.hold(2.2)                  # jump there

    os.makedirs(os.path.join(ROOT, "docs"), exist_ok=True)
    still.save(os.path.join(ROOT, "docs", "overview.png"))
    with tempfile.TemporaryDirectory() as tmp:
        for i, f in enumerate(rec.frames):
            f.save(os.path.join(tmp, f"{i:04d}.png"))
        out = os.path.join(ROOT, "docs", "overview.gif")
        subprocess.run(["ffmpeg", "-y", "-loglevel", "error", "-framerate", str(FPS),
                        "-i", os.path.join(tmp, "%04d.png"), "-vf",
                        "split[a][b];[a]palettegen=max_colors=128:stats_mode=diff[p];"
                        "[b][p]paletteuse=dither=none:diff_mode=rectangle", out], check=True)
    tmux("kill-server", check=False)
    print(f"{len(rec.frames)} frames → docs/overview.gif, docs/overview.png")


if __name__ == "__main__":
    main()
