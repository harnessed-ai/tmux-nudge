#!/usr/bin/env python3
"""Record the README's media: drive a real tmux client on a pty, emulate its screen with
pyte (so labels and the popup are captured exactly), and draw frames with a Nerd Font.

    python3 -m venv .venv && .venv/bin/pip install pyte pillow fonttools
    .venv/bin/python demo/record.py [hero] [overview]     # default: both

hero      docs/hero.gif: an agent asks, its label blinks, prefix + g goes there
overview  docs/overview.gif and docs/overview.png: the popup

Runs on an isolated tmux server (-L nudge-watch-demo) with staged agents; never touches your
own. Glyphs missing from the main font (e.g. ⌬) fall back to FALLBACK_FONTS, the way a
terminal would.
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
COLS, ROWS = 92, 15
FPS = 10
FONT_DIR = os.path.expanduser("~/Library/Fonts")
FONT = os.environ.get("DEMO_FONT", os.path.join(FONT_DIR, "MesloLGMDZNerdFontMono-Regular.ttf"))
FONT_BOLD = os.environ.get("DEMO_FONT_BOLD", os.path.join(FONT_DIR, "MesloLGMDZNerdFontMono-Bold.ttf"))
FONT_SIZE = 17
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
        self.caption = ""  # the key being pressed, shown above the terminal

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
        pad, bar = 16, 26
        w, h = COLS * self.cw + 2 * pad, ROWS * self.ch + 2 * pad + bar
        img = Image.new("RGB", (w, h), BG)  # square corners: no dark tips on a light page
        d = ImageDraw.Draw(img)
        for i, c in enumerate([(255, 95, 86), (255, 189, 46), (39, 201, 63)]):
            d.ellipse([pad + i * 20, 10, pad + i * 20 + 12, 22], fill=c)
        if self.caption:
            tw = self.bold.getlength(self.caption)
            x0 = (w - tw) / 2 - 14
            d.rounded_rectangle([x0, 5, x0 + tw + 28, 5 + self.ch + 6], radius=6, fill=(97, 175, 239))
            d.text((x0 + 14, 8), self.caption, font=self.bold, fill=(20, 22, 26))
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


FAKE = os.path.join(ROOT, "demo", "fake-agent.sh")
NUDGE = os.path.join(ROOT, "bin", "nudge")


def start(cols, rows, *first):
    """A fresh isolated server whose first window runs the command `first`."""
    global COLS, ROWS
    COLS, ROWS = cols, rows
    tmux("kill-server", check=False)
    subprocess.run(["tmux", "-L", SOCK, "-f", os.path.join(ROOT, "demo", "tmux.conf"), "new-session",
                    "-d", "-s", "main", "-x", str(cols), "-y", str(rows), "-n", "api", *first], check=True)


def agent(target, tool, state, name, since=0, activity=""):
    """Give a pane an agent's @agent_* state, as the agent hook would; returns its id."""
    pid = tmux("display-message", "-p", "-t", target, "#{pane_id}")
    for k, v in [("@agent_tool", tool), ("@agent_name", name), ("@agent_activity", activity),
                 ("@agent_state_since", str(int(time.time()) - since)), ("@agent_state", state)]:
        tmux("set-option", "-p", "-t", pid, k, v)
    subprocess.run([NUDGE, "sync", "-t", pid], env={**os.environ, "NUDGE_SOCKET": SOCK}, check=True)
    return pid


def say(pane, line):
    tmux("send-keys", "-t", pane, "-l", line)
    tmux("send-keys", "-t", pane, "Enter")


def save_gif(frames, name):
    out = os.path.join(ROOT, "docs", name)
    with tempfile.TemporaryDirectory() as tmp:
        for i, f in enumerate(frames):
            f.save(os.path.join(tmp, f"{i:04d}.png"))
        subprocess.run(["ffmpeg", "-y", "-loglevel", "error", "-framerate", str(FPS),
                        "-i", os.path.join(tmp, "%04d.png"), "-vf",
                        "split[a][b];[a]palettegen=max_colors=128:stats_mode=diff[p];"
                        "[b][p]paletteuse=dither=none:diff_mode=rectangle", out], check=True)
    print(f"docs/{name}: {len(frames) / FPS:.0f}s, {os.path.getsize(out) // 1024} KB, {frames[0].size}")


def press(rec, keys, caption, seconds):
    rec.caption = caption
    rec.hold(0.7)
    rec.keys(keys)
    rec.hold(0.9)
    rec.caption = ""
    rec.hold(seconds)


def hero():
    start(92, 15, FAKE, "fix the flaky login test", "Reading src/auth/login.ts", "Found a race in session refresh",
          "Editing login.ts…")
    tmux("split-window", "-h", "-t", "main:api", FAKE, "make the e2e suite pass", "2 failures in checkout.spec.ts",
         "Fixed the stale selector")
    tmux("select-pane", "-t", "main:api.1")
    tmux("new-session", "-d", "-s", "infra", "-n", "deploy", "-x", "92", "-y", "15",
         FAKE, "review PR #42", "3 files changed", "Checking the migration…")
    agent("main:api.1", "claude", "working", "fix-login", 95, "Edit: login.ts")
    e2e = agent("main:api.2", "claude", "working", "e2e-suite", 12, "Bash: npm test")
    review = agent("infra:deploy", "codex", "working", "review-pr-42", 200)
    rec = Recorder()
    rec.attach()
    time.sleep(1.5)

    rec.hold(1.5)                                      # two agents working
    say(e2e, "?Allow Bash: npm test?  (y/n)")
    agent(e2e, "claude", "blocked", "e2e-suite", 0, "Bash: npm test")
    rec.hold(3.2)                                      # one asks: its label blinks
    say(review, "+Approved: 2 suggestions left")
    agent(review, "codex", "done", "review-pr-42")
    rec.hold(2.0)                                      # one finishes in another session
    press(rec, b"\x02g", "prefix + g", 0.6)            # to the one that's waiting
    say(e2e, "+Allowed. Running npm test…")
    agent(e2e, "claude", "working", "e2e-suite", 0, "Bash: npm test")
    rec.hold(1.4)
    press(rec, b"\x02g", "prefix + g", 1.6)            # and to the one that finished
    save_gif(rec.frames, "hero.gif")
    return rec


def overview():
    start(100, 28, FAKE, "fix the flaky login test", "Reading src/auth/login.ts",
          "Found a race in session refresh", "Editing login.ts…")
    tmux("split-window", "-h", "-t", "main:api", FAKE, "refactor auth middleware",
         "Mapping call sites (14)", "Extracting verifyToken()…")
    tmux("new-window", "-d", "-t", "main", "-n", "web", FAKE, "make the e2e suite pass",
         "2 failures in checkout.spec.ts", "Fixed the stale selector", "?Allow Bash: npm test?  (y/n)")
    tmux("new-session", "-d", "-s", "infra", "-n", "deploy", "-x", "100", "-y", "28",
         FAKE, "review PR #42", "3 files changed", "+Approved: 2 suggestions left")
    login = agent("main:api.1", "claude", "working", "fix-login", 95, "Edit: login.ts")
    agent("main:api.2", "kiro", "working", "refactor-auth", 40, "Grep: verifyToken")
    agent("infra:deploy", "codex", "done", "review-pr-42", 300)
    e2e = agent("main:web", "claude", "blocked", "e2e-suite", 8, "Bash: npm test")
    tmux("select-pane", "-t", login)
    rec = Recorder()
    rec.attach()
    time.sleep(1.5)

    rec.hold(1.2)
    rec.caption = "prefix + a"
    rec.hold(0.6)
    rec.keys(b"\x02a")
    rec.hold(0.9)
    rec.caption = ""
    first = len(rec.frames)
    rec.hold(2.6)                                      # opens on the one that's waiting
    lit = [i for i in range(first, len(rec.frames)) if rec.bright[i]]
    rec.frames[lit[-1] if lit else -1].save(os.path.join(ROOT, "docs", "overview.png"))
    press(rec, b"n", "n: next", 1.4)
    press(rec, b"n", "n: next", 1.0)
    press(rec, b"\r", "Enter: go there", 1.6)
    save_gif(rec.frames, "overview.gif")
    return rec


def main():
    if not shutil.which("tmux") or not shutil.which("ffmpeg"):
        sys.exit("needs tmux and ffmpeg")
    subprocess.run([os.path.join(ROOT, "scripts", "install-watch.sh")], check=True)
    scenes = {"hero": hero, "overview": overview}
    try:
        for name in sys.argv[1:] or scenes:
            scenes[name]()
    finally:
        tmux("kill-server", check=False)


if __name__ == "__main__":
    main()
