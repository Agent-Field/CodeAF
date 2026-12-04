#!/usr/bin/env python3
"""Pin the start-up probe's warm-up: a restart is measured with nothing of the
first start still running.

The engine the probe measures is replaced by a stub that has the behaviours
that matter here, taken from `codeaf app` and `codeaf clock`:

  app    starts a detached clock, writes a hello line, and ends when its stdin
         closes (the window closing). With STUB_CLOCK_AT_EXIT it starts the
         clock only then, the way a launch that comes late would;
  clock  returns at once when another process holds the home's clock lock, and
         otherwise holds it, leaving a moment after the process that started it
         has gone (the poll a real clock waits out). It records each SIGTERM it
         is sent and leaves on it; with STUB_CLOCK_LIFETIME it leaves by itself
         after that many seconds.

The stub tells the test what it is doing through files in the home, never
through sleeps: `clock.ready` once the clock holds the lock, `term.log` for each
SIGTERM received.
"""

import argparse
import importlib.util
import os
from pathlib import Path
import shutil
import signal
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
os.makedirs(home, exist_ok=True)

def start_clock():
    child = subprocess.Popen([sys.argv[0], "clock"], start_new_session=True, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    with open(os.path.join(home, "clock.pid"), "w") as f:
        f.write(str(child.pid))

if sys.argv[1] == "app":
    late = os.environ.get("STUB_CLOCK_AT_EXIT")
    if not late:
        start_clock()
    print(json.dumps({"event": "hello"}), flush=True)
    sys.stdin.read()
    if late:
        start_clock()
elif sys.argv[1] == "clock":
    lock = open(os.path.join(home, "clock.lock"), "a+")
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
    lifetime = float(os.environ.get("STUB_CLOCK_LIFETIME", "0"))
    started = time.time()
    parent = os.getppid()
    gone = None
    while True:
        time.sleep(0.05)
        if lifetime and time.time() - started > lifetime:
            break
        if os.getppid() != parent:
            gone = gone or time.time()
            if time.time() - gone > 1.5:
                break
'''

IGNORER = (
    "import os, signal, time\n"
    "signal.signal(signal.SIGTERM, signal.SIG_IGN)\n"
    "open(os.environ['IGNORER_READY'], 'w').close()\n"
    "time.sleep(60)\n"
)


def wait_for(path, seconds=10.0):
    deadline = time.time() + seconds
    while not os.path.exists(path):
        if time.time() > deadline:
            raise AssertionError(f"{path} never appeared")
        time.sleep(0.02)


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
        # Whatever a test leaves running is stopped, by the probe's own door.
        self.addCleanup(lambda: probe.stop_home(self.home, patience=1.0))

    def term_log(self):
        try:
            with open(os.path.join(self.home, "term.log")) as f:
                return f.read().split()
        except OSError:
            return []

    def test_the_warm_up_leaves_nothing_of_its_own_holding_the_home(self):
        # CONTRACT: after the warm-up returns, the clock the warm-up engine
        # started is gone and the home's clock lock is free.
        probe.warm_start(self.binary, self.env, self.root, self.args)
        self.assertTrue(lock_is_free(os.path.join(self.home, "clock.lock")), "the warm-up's clock still holds the home")
        self.assertEqual(probe.home_processes(self.home), [])

    def test_a_clock_launched_as_the_engine_ends_is_still_stopped(self):
        # CONTRACT: the processes are found after the engine has ended, so a
        # clock that was not there when the warm-up looked is stopped too.
        self.env["STUB_CLOCK_AT_EXIT"] = "1"
        probe.warm_start(self.binary, self.env, self.root, self.args)
        self.assertTrue(os.path.exists(os.path.join(self.home, "clock.pid")), "the stub never started its late clock")
        self.assertTrue(lock_is_free(os.path.join(self.home, "clock.lock")), "the late clock still holds the home")
        self.assertEqual(probe.home_processes(self.home), [])

    def test_a_measured_clock_after_the_warm_up_reaches_ready_and_is_stopped_politely(self):
        # CONTRACT: `--mode clock --restart` reports a real reading of a clock
        # that did run, and ends it with SIGTERM (the warm-up's clock is the
        # first to get one, the measured clock the second).
        result = probe.run_long(self.binary, self.env, self.args, "clock", self.root)
        self.assertGreater(result["ready_ms"], 0)
        self.assertGreater(result["rss_ready"], 0)
        self.assertGreater(result["rss_idle"], 0)
        self.assertEqual(len(self.term_log()), 2, "the measured clock was not ended with SIGTERM")

    def test_a_clock_that_ends_by_itself_before_ready_is_an_error_not_a_measurement(self):
        # CONTRACT: with the home held by another process the clock returns at
        # once; the probe says that instead of reporting it as a start time.
        holder = subprocess.Popen([self.binary, "clock"], env=self.env, start_new_session=True)
        self.addCleanup(holder.wait)
        self.addCleanup(holder.terminate)
        wait_for(os.path.join(self.home, "clock.ready"))
        args = argparse.Namespace(**{**vars(self.args), "restart": False})
        with self.assertRaises(SystemExit) as raised:
            probe.run_long(self.binary, self.env, args, "clock", self.root)
        self.assertIn("clock ended before it was ready", str(raised.exception))

    def test_a_clock_that_leaves_during_the_idle_window_is_an_error(self):
        # CONTRACT: readings of a process that was gone are never reported as
        # a run that succeeded.
        self.env["STUB_CLOCK_LIFETIME"] = "1.0"
        args = argparse.Namespace(**{**vars(self.args), "restart": False, "idle": 2.0})
        with self.assertRaises(SystemExit) as raised:
            probe.run_long(self.binary, self.env, args, "clock", self.root)
        self.assertIn("ended during the idle window", str(raised.exception))

    def test_a_process_of_the_home_that_ignores_the_polite_stop_is_killed(self):
        # CONTRACT: stop_home returns only when none of the home's processes is
        # left, and what ignores SIGTERM is killed.
        ready = os.path.join(self.temp, "ignorer.ready")
        env = dict(self.env, IGNORER_READY=ready)
        ignorer = subprocess.Popen([sys.executable, "-c", IGNORER], env=env, start_new_session=True)
        self.addCleanup(ignorer.wait)
        wait_for(ready)
        probe.stop_home(self.home, patience=0.5)
        self.assertEqual(ignorer.wait(timeout=5), -signal.SIGKILL)

    def test_a_process_that_is_not_of_the_home_is_left_alone(self):
        # CONTRACT: a stranger (what a reused pid would be) is told apart by its
        # environment, and is never signalled.
        stranger_env = {k: v for k, v in os.environ.items() if not k.startswith("CODEAF_")}
        stranger = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(60)"], env=stranger_env, start_new_session=True)
        self.addCleanup(stranger.wait)
        self.addCleanup(stranger.kill)
        self.assertFalse(probe.lives_in_home(stranger.pid, self.home))
        probe.stop_home(self.home, patience=0.5)
        self.assertIsNone(stranger.poll(), "the probe signalled a process that is not of its home")


if __name__ == "__main__":
    unittest.main()
