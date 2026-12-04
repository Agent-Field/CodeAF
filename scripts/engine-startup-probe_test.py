#!/usr/bin/env python3
"""Pin the start-up probe's warm-up: a restart is measured with nothing of the
first start still running.

The engine the probe measures is replaced by a stub that has the two behaviours
that matter here, taken from `codeaf app` and `codeaf clock`:

  app    starts a detached clock, writes a hello line, and ends when its stdin
         closes (the window closing);
  clock  returns at once when another process holds the home's clock lock, and
         otherwise holds it, leaving a moment after the process that started it
         has gone (the poll a real clock waits out).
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
lock_path = os.path.join(home, "clock.lock")
if sys.argv[1] == "app":
    child = subprocess.Popen([sys.argv[0], "clock"], start_new_session=True, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    with open(os.path.join(home, "clock.pid"), "w") as f:
        f.write(str(child.pid))
    print(json.dumps({"event": "hello"}), flush=True)
    sys.stdin.read()
elif sys.argv[1] == "clock":
    lock = open(lock_path, "a+")
    try:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError:
        sys.exit(0)
    parent = os.getppid()
    gone = None
    while True:
        time.sleep(0.05)
        if os.getppid() != parent:
            gone = gone or time.time()
            if time.time() - gone > 1.5:
                break
'''


def alive(pid):
    return bool(probe.descendants_alive([pid]))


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
        self.env = probe.environment(self.root)
        self.args = argparse.Namespace(restart=True, inittrace=False, heap_dir="", requests=[], settle=0.3, warm=0.0, idle=0.3, goroutines=False, profile_seconds=0, profile_delay=1)

    def clock_pid(self):
        with open(os.path.join(self.root, ".codeaf", "clock.pid")) as f:
            return int(f.read())

    def test_the_warm_up_leaves_no_process_of_its_own_running(self):
        # CONTRACT: after the warm-up returns, the clock the warm-up engine
        # started is gone, so the home is not held.
        probe.warm_start(self.binary, self.env, self.root, self.args)
        pid = self.clock_pid()
        self.addCleanup(lambda: alive(pid) and os.kill(pid, signal.SIGKILL))
        self.assertFalse(alive(pid), "the warm-up's clock is still running")

    def test_a_measured_clock_after_the_warm_up_reaches_ready(self):
        # CONTRACT: `--mode clock --restart` reports a real ready time and the
        # process's memory, not the milliseconds a held home gives up in.
        result = probe.run_long(self.binary, self.env, self.args, "clock", self.root)
        self.assertGreater(result["ready_ms"], 50)
        self.assertIsNotNone(result["rss_ready"])
        self.assertIsNotNone(result["rss_idle"])

    def test_a_clock_that_ends_by_itself_is_an_error_not_a_measurement(self):
        # CONTRACT: with the home held by another process the clock returns at
        # once; the probe says that instead of reporting it as a start time.
        holder = subprocess.Popen([self.binary, "clock"], env=self.env, start_new_session=True)
        self.addCleanup(holder.wait)
        self.addCleanup(holder.terminate)
        time.sleep(0.5)
        args = argparse.Namespace(**{**vars(self.args), "restart": False})
        with self.assertRaises(SystemExit) as raised:
            probe.run_long(self.binary, self.env, args, "clock", self.root)
        self.assertIn("clock ended before it was ready", str(raised.exception))

    def test_a_process_that_ignores_the_polite_stop_is_killed(self):
        # CONTRACT: stop_started returns only when every pid it was given is gone.
        ignorer = subprocess.Popen([sys.executable, "-c", "import signal,time; signal.signal(signal.SIGTERM, signal.SIG_IGN); time.sleep(60)"], start_new_session=True)
        self.addCleanup(ignorer.wait)
        time.sleep(0.3)
        probe.stop_started([ignorer.pid], patience=0.5)
        self.assertIsNotNone(ignorer.poll() if ignorer.poll() is not None else _reap(ignorer))


def _reap(proc):
    try:
        return proc.wait(timeout=5)
    except subprocess.TimeoutExpired:
        proc.kill()
        return None


if __name__ == "__main__":
    unittest.main()
