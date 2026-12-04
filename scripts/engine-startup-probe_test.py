#!/usr/bin/env python3
"""Pin the start-up probe's warm-up: a restart is measured once the first
start's clock has let go of the home.

The engine the probe measures is replaced by a stub that has the behaviours
that matter here, taken from `codeaf app` and `codeaf clock`:

  app    starts a detached clock, writes a hello line, and ends when its stdin
         closes (the window closing);
  clock  returns at once when another process holds the home's clock lock
         (v3/automations/clock.lock), and otherwise holds it, leaving a moment
         after the process that started it has gone (the poll a real clock
         waits out). It records each SIGTERM it is sent and leaves on it.

The stub tells the test what it is doing through files in the home, never
through sleeps: `clock.ready` once the clock holds the lock, `term.log` for each
SIGTERM received.
"""

import argparse
import importlib.util
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time
import unittest
import warnings

warnings.simplefilter("ignore", ResourceWarning)

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("engine_startup_probe", HERE / "engine-startup-probe.py")
probe = importlib.util.module_from_spec(spec)
spec.loader.exec_module(probe)

STUB = r'''#!/usr/bin/env python3
import fcntl, json, os, signal, subprocess, sys, time

home = os.environ["CODEAF_HOME"]
folder = os.path.join(home, "v3", "automations")
os.makedirs(folder, exist_ok=True)

if sys.argv[1] == "app":
    subprocess.Popen([sys.argv[0], "clock"], start_new_session=True, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    print(json.dumps({"event": "hello"}), flush=True)
    sys.stdin.read()
elif sys.argv[1] == "clock":
    lock = open(os.path.join(folder, "clock.lock"), "a+")
    try:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError:
        sys.exit(0)
    def on_term(signum, frame):
        with open(os.path.join(home, "term.log"), "a") as f:
            f.write("%d\n" % os.getpid())
        os._exit(0)
    signal.signal(signal.SIGTERM, on_term)
    open(os.path.join(home, "clock.ready"), "w").close()
    parent = os.getppid()
    gone = None
    while True:
        time.sleep(0.05)
        if os.getppid() != parent:
            gone = gone or time.time()
            if time.time() - gone > 1.5:
                break
'''


def wait_for(path, seconds=10.0):
    deadline = time.time() + seconds
    while not os.path.exists(path):
        if time.time() > deadline:
            raise AssertionError(f"{path} never appeared")
        time.sleep(0.02)


def lock_path(home):
    return os.path.join(home, "v3", "automations", "clock.lock")


def lock_is_free(path):
    """True when nothing holds the lock file: the same flock the clock takes."""
    import fcntl

    with open(path, "a+") as f:
        try:
            fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except OSError:
            return False
        return True


class WarmUpTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.mkdtemp(prefix="probe-test-")
        self.addCleanup(shutil.rmtree, self.temp, True)
        self.binary = os.path.join(self.temp, "codeaf")
        with open(self.binary, "w") as f:
            f.write(STUB)
        os.chmod(self.binary, 0o755)
        self.root = os.path.join(self.temp, "home")
        os.makedirs(self.root)
        self.home = os.path.join(self.root, ".codeaf")
        self.env = probe.environment(self.root)
        self.args = argparse.Namespace(restart=True, inittrace=False, heap_dir="", requests=[], settle=0.3, warm=0.0, idle=0.3, goroutines=False, profile_seconds=0, profile_delay=1)

    def hold_the_home(self):
        """A stub clock that holds the home and has this test for a parent, so it stays."""
        holder = subprocess.Popen([self.binary, "clock"], env=self.env, start_new_session=True)
        self.addCleanup(holder.wait)
        self.addCleanup(holder.terminate)
        wait_for(os.path.join(self.home, "clock.ready"))
        return holder

    def term_log(self):
        try:
            with open(os.path.join(self.home, "term.log")) as f:
                return f.read().split()
        except OSError:
            return []

    def test_the_warm_up_returns_only_when_the_first_starts_clock_has_let_go(self):
        # CONTRACT: after the warm-up returns, nothing holds the home's clock
        # lock, and nothing was signalled to make it so: the clock left by itself.
        probe.warm_start(self.binary, self.env, self.root, self.args)
        self.assertTrue(os.path.exists(os.path.join(self.home, "clock.ready")), "the stub never started its clock")
        self.assertTrue(lock_is_free(lock_path(self.home)), "the warm-up's clock still holds the home")
        self.assertEqual(self.term_log(), [], "the warm-up signalled a process")

    def test_a_home_that_stays_held_is_an_error_not_a_restart(self):
        # CONTRACT: a home still held after the patience is reported, and the
        # holder is left alone.
        holder = self.hold_the_home()
        with self.assertRaises(SystemExit) as raised:
            probe.wait_until_home_is_free(self.home, patience=0.5)
        self.assertIn("still holds the clock lock", str(raised.exception))
        self.assertIsNone(holder.poll(), "the probe ended a process it only meant to wait for")

    def test_looking_at_the_lock_neither_creates_it_nor_takes_it(self):
        # CONTRACT: asking whether the home is held changes nothing about it.
        self.assertFalse(probe.home_is_held(self.home))
        self.assertFalse(os.path.exists(lock_path(self.home)), "looking created the lock file")
        self.hold_the_home()
        self.assertTrue(probe.home_is_held(self.home))
        self.assertTrue(probe.home_is_held(self.home), "looking let go of the holder's lock")

    def test_a_measured_clock_after_the_warm_up_reaches_ready_and_is_stopped_politely(self):
        # CONTRACT: `--mode clock --restart` reports a real reading of a clock
        # that did run, and ends it with SIGTERM (the warm-up's clock left by
        # itself, so the measured clock is the only one signalled).
        result = probe.run_long(self.binary, self.env, self.args, "clock", self.root)
        self.assertGreater(result["ready_ms"], 0)
        self.assertGreater(result["rss_ready"], 0)
        self.assertGreater(result["rss_idle"], 0)
        self.assertEqual(len(self.term_log()), 1, "the measured clock was not ended with SIGTERM")

    def test_a_clock_that_ends_by_itself_before_ready_is_an_error_not_a_measurement(self):
        # CONTRACT: with the home held by another process the clock returns at
        # once; the probe says that instead of reporting it as a start time.
        self.hold_the_home()
        args = argparse.Namespace(**{**vars(self.args), "restart": False})
        with self.assertRaises(SystemExit) as raised:
            probe.run_long(self.binary, self.env, args, "clock", self.root)
        self.assertIn("clock ended before it was ready", str(raised.exception))

    def test_only_a_clock_that_has_ended_is_an_error(self):
        # CONTRACT: readings of a clock that was gone are never reported as a
        # run that succeeded, while an app that ends is reported as it always was.
        gone = subprocess.Popen([sys.executable, "-c", "pass"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        gone.wait()
        with self.assertRaises(SystemExit) as raised:
            probe.require_running(gone, "clock", "during the idle window", [])
        self.assertIn("clock ended during the idle window", str(raised.exception))
        self.assertIsNone(probe.require_running(gone, "app", "during the idle window", []))
        probe.close_pipes(gone)
        live = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(60)"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        self.addCleanup(probe.close_pipes, live)
        self.addCleanup(live.wait)
        self.addCleanup(live.kill)
        self.assertIsNone(probe.require_running(live, "clock", "during the idle window", []))


if __name__ == "__main__":
    unittest.main()
