#!/usr/bin/env python3
"""Measure one codeaf engine process: time to ready, resident memory, idle CPU.

    scripts/engine-startup-probe.py --bin bin/codeaf --mode app
    scripts/engine-startup-probe.py --bin bin/codeaf --mode clock --runs 5
    scripts/engine-startup-probe.py --bin bin/codeaf --mode version

Modes, and what "ready" means for each:

  version   `codeaf --version`: the process floor (runtime start, package init).
  app       `codeaf app --home <dir>`, the desktop's engine. Ready is the first
            line it writes, the `hello` event (docs/design/app-v3/PROTOCOL.md).
  clock     `codeaf clock`, the process that runs automations while a window is
            open. Ready is its folder's holder claim appearing; with no wire it
            is judged by the process having settled (RSS stops growing for
            --settle seconds).

EVERY RUN USES A THROWAWAY HOME. The probe makes a temporary directory, points
HOME and CODEAF_HOME at it, and never reads or writes ~/.codeaf. --fixture demo
seeds it with cmd/codeaf-demo-home (three projects, twelve conversations,
automations, memory); --fixture empty leaves it fresh.

After ready the probe sits idle for --idle seconds and reports, per run:

  ready_ms     wall time from exec to ready
  rss_ready    resident MB at ready, rss_idle resident MB at the end of idle
  hwm_mb       the kernel's peak resident MB
  cpu_pct      CPU seconds used while idle, over the idle wall seconds, in
               percent of ONE core, taken from /proc (Linux) or ps (macOS)
  wakeups_s    voluntary context switches per second while idle, summed over
               threads (Linux): the process going to sleep and being woken
  threads      OS threads at the end of idle
  children     what the process started: pid, command and resident MB

--goroutines sends SIGQUIT at the end and prints the goroutine census from the
runtime's own dump (which ends the process), so it is the LAST thing a run does.
--inittrace runs with GODEBUG=inittrace=1 and prints the package initialisations
that cost the most, from the same dump the runtime writes on stderr.

The numbers are for comparing two builds on the SAME machine: run the probe
against the baseline binary and the candidate binary, back to back, on the same
fixture, and compare medians. Nothing here gates on a wall-clock threshold; the
tests beside the code pin counts and bytes instead.
"""

import argparse
import json
import os
import re
import shutil
import signal
import statistics
import subprocess
import sys
import tempfile
import threading
import time

IS_LINUX = sys.platform.startswith("linux")
CLK_TCK = os.sysconf("SC_CLK_TCK") if hasattr(os, "sysconf") else 100


def proc_rss_mb(pid):
    """Resident MB of a process, or None when it is gone."""
    if IS_LINUX:
        try:
            with open(f"/proc/{pid}/status") as f:
                for line in f:
                    if line.startswith("VmRSS:"):
                        return int(line.split()[1]) / 1024.0
        except OSError:
            return None
        return None
    out = subprocess.run(["ps", "-o", "rss=", "-p", str(pid)], capture_output=True, text=True)
    text = out.stdout.strip()
    return int(text) / 1024.0 if text else None


def proc_split_mb(pid):
    """(anonymous, file-backed) resident MB. Linux only.

    File-backed is the executable's own pages the kernel has mapped in: what the
    process touched while it started, plus the read-ahead around each touch.
    Anonymous is what the Go runtime and the program allocated."""
    if not IS_LINUX:
        return None, None
    anon = file = None
    try:
        with open(f"/proc/{pid}/status") as f:
            for line in f:
                if line.startswith("RssAnon:"):
                    anon = int(line.split()[1]) / 1024.0
                elif line.startswith("RssFile:"):
                    file = int(line.split()[1]) / 1024.0
    except OSError:
        pass
    return anon, file


def proc_hwm_mb(pid):
    if not IS_LINUX:
        return None
    try:
        with open(f"/proc/{pid}/status") as f:
            for line in f:
                if line.startswith("VmHWM:"):
                    return int(line.split()[1]) / 1024.0
    except OSError:
        return None
    return None


def proc_switches(pid):
    """Voluntary context switches summed over every thread: each one is the
    process going to sleep and being woken, so the delta over an idle window is
    its wake-ups. Linux only."""
    if not IS_LINUX:
        return None
    total = 0
    try:
        for tid in os.listdir(f"/proc/{pid}/task"):
            with open(f"/proc/{pid}/task/{tid}/status") as f:
                for line in f:
                    if line.startswith("voluntary_ctxt_switches:"):
                        total += int(line.split()[1])
    except OSError:
        return None
    return total


def proc_threads(pid):
    if not IS_LINUX:
        return None
    try:
        with open(f"/proc/{pid}/status") as f:
            for line in f:
                if line.startswith("Threads:"):
                    return int(line.split()[1])
    except OSError:
        return None
    return None


def proc_cpu_seconds(pid):
    """User plus system CPU seconds the process has used so far."""
    if IS_LINUX:
        try:
            with open(f"/proc/{pid}/stat") as f:
                fields = f.read().rsplit(")", 1)[1].split()
            return (int(fields[11]) + int(fields[12])) / CLK_TCK
        except (OSError, IndexError, ValueError):
            return None
    out = subprocess.run(["ps", "-o", "time=", "-p", str(pid)], capture_output=True, text=True)
    text = out.stdout.strip()
    if not text:
        return None
    seconds = 0.0
    for part in text.split(":"):
        seconds = seconds * 60 + float(part)
    return seconds


def children_of(pid):
    """Direct and indirect children as (pid, command, rss_mb)."""
    out = subprocess.run(["ps", "-A", "-o", "pid=,ppid=,rss=,args="], capture_output=True, text=True)
    table = {}
    for line in out.stdout.splitlines():
        parts = line.split(None, 3)
        if len(parts) < 4:
            continue
        table[int(parts[0])] = (int(parts[1]), int(parts[2]) / 1024.0, parts[3])
    found = []
    frontier = [pid]
    while frontier:
        parent = frontier.pop()
        for child, (ppid, rss, args) in table.items():
            if ppid == parent:
                found.append((child, args[:90], rss))
                frontier.append(child)
    return found


def seed_catalog(root, template):
    """Put a model catalog cache the engine will find fresh, so no process fetches
    the listing: the file's own date is set to now. The template is any catalog
    cache (a copy of one from a machine that has used codeaf)."""
    with open(template) as f:
        cache = json.load(f)
    cache["fetched_at"] = time.strftime("%Y-%m-%dT%H:%M:%S.000000000Z", time.gmtime())
    os.makedirs(os.path.join(root, ".codeaf"), exist_ok=True)
    with open(os.path.join(root, ".codeaf", "model-catalog.json"), "w") as f:
        json.dump(cache, f)


def make_home(fixture, demo_bin, catalog=""):
    root = tempfile.mkdtemp(prefix="codeaf-probe-")
    if fixture == "demo":
        if not demo_bin or not os.path.exists(demo_bin):
            sys.exit("--fixture demo needs the seeder: go build -o bin/codeaf-demo-home ./cmd/codeaf-demo-home")
        subprocess.run([demo_bin, "--into", root, "--keep"], check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    if catalog:
        seed_catalog(root, catalog)
    return root


def environment(root):
    env = dict(os.environ)
    env["HOME"] = root
    env["CODEAF_HOME"] = os.path.join(root, ".codeaf")
    for key in list(env):
        if key.startswith("CODEAF_") and key not in ("CODEAF_HOME",):
            del env[key]
    env["CODEAF_TELEMETRY"] = "off"
    env["DO_NOT_TRACK"] = "1"
    for key in ("OPENROUTER_API_KEY", "OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY"):
        env.pop(key, None)
    return env


def run_version(binary, env, args):
    start = time.perf_counter()
    proc = subprocess.Popen([binary, "--version"], env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    proc.communicate()
    ready = (time.perf_counter() - start) * 1000
    return {"ready_ms": ready}


def close_pipes(proc):
    """Close the pipes of an engine that has ended, ignoring one already closed."""
    for pipe in (proc.stdin, proc.stdout, proc.stderr):
        try:
            pipe.close()
        except (OSError, ValueError):
            pass


def read_stderr(proc, sink):
    for line in proc.stderr:
        sink.append(line.decode("utf-8", "replace"))


def clock_lock_path(home):
    """The file the clock holds a lock on for as long as it runs (v3/automations/clock.lock)."""
    return os.path.join(home, "v3", "automations", "clock.lock")


def home_is_held(home):
    """True when some process holds the home's clock lock.

    It is the same non-blocking flock(2) the clock takes, tried on a read-only
    descriptor so that looking neither creates the file nor changes who holds
    it; a lock that was free is released again at once."""
    import fcntl

    try:
        fd = os.open(clock_lock_path(home), os.O_RDONLY)
    except OSError:
        return False
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError:
        return True
    finally:
        os.close(fd)
    return False


def wait_until_home_is_free(home, patience=30.0):
    """Wait until nothing holds the home's clock lock, or say who is in the way.

    The desktop engine starts a `codeaf clock` that outlives it (detached, so it
    can serve another window) and holds the lock until it notices its window has
    closed, up to one 2 second poll later. A measured `codeaf clock` started in
    that gap finds the home held and returns at once, which is how
    `--mode clock --restart` used to report about a millisecond and no memory.
    Nothing is signalled here: the clock leaves by itself, so the probe only
    waits, and a lock that is free is looked at a second time after a pause, so
    a clock that was only just starting is not mistaken for none. A home still
    held after `patience` seconds is an error, because a restart measured with
    something holding the home is not a restart."""
    give_up = time.perf_counter() + patience
    while True:
        if not home_is_held(home):
            time.sleep(1.0)
            if not home_is_held(home):
                return
        if time.perf_counter() > give_up:
            sys.exit(f"something still holds the clock lock of {home} {patience:.0f} seconds after the warm-up ended; is another codeaf running on it?")
        time.sleep(0.1)


def warm_start(binary, env, root, args):
    """One throwaway start on the same home, so the measured one is a restart.

    The first engine's clock is waited out before this returns, whichever mode
    is measured next: the measured engine must find the home as a person's
    second start does, with the first start's clock no longer holding it."""
    home = os.path.join(root, ".codeaf")
    argv = [binary, "app", "--home", home]
    proc = subprocess.Popen(argv, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, cwd=root)
    proc.stdout.readline()
    time.sleep(2.0)
    proc.stdin.close()
    try:
        proc.wait(timeout=30)
    except subprocess.TimeoutExpired:
        proc.kill()
        proc.wait()
    proc.stdout.close()
    wait_until_home_is_free(home)


def require_running(proc, mode, when, stderr_lines, hint=""):
    """Say so, instead of reporting readings, when a clock has ended on its own.

    A clock that is gone was never measured. The usual cause is another process
    holding the home's clock lock, which a clock answers by returning at once.
    An app that ends is reported as it always was, so this is for the clock."""
    if mode != "clock" or proc.poll() is None:
        return
    time.sleep(0.2)
    close_pipes(proc)
    sys.exit(f"the clock ended {when} (exit {proc.returncode}){hint}\n" + "".join(stderr_lines)[-2000:])


def run_long(binary, env, args, mode, root):
    if args.restart:
        warm_start(binary, env, root, args)
    argv = [binary] + (["app", "--home", os.path.join(root, ".codeaf")] if mode == "app" else ["clock"])
    if args.inittrace:
        env["GODEBUG"] = (env.get("GODEBUG", "") + ",inittrace=1").lstrip(",")
    if args.heap_dir:
        os.makedirs(args.heap_dir, mode=0o700, exist_ok=True)
        os.chmod(args.heap_dir, 0o700)
        env["CODEAF_DIAGNOSTIC_PROFILE_DIR"] = args.heap_dir
        env["CODEAF_DIAGNOSTIC_PROFILE_SECONDS"] = str(max(1, int(args.profile_seconds or args.idle)))
        if args.profile_delay > 0:
            env["CODEAF_DIAGNOSTIC_PROFILE_DELAY"] = str(args.profile_delay)
        env["CODEAF_DIAGNOSTIC_PROFILE_HEAP"] = "1"
    stderr_lines = []
    start = time.perf_counter()
    proc = subprocess.Popen(argv, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, cwd=root)
    reader = threading.Thread(target=read_stderr, args=(proc, stderr_lines), daemon=True)
    reader.start()
    result = {}
    drain = None
    if mode == "app":
        line = proc.stdout.readline()
        result["ready_ms"] = (time.perf_counter() - start) * 1000
        if not line:
            time.sleep(0.2)
            close_pipes(proc)
            sys.exit("the engine ended before its hello:\n" + "".join(stderr_lines)[-2000:])
        try:
            hello = json.loads(line)
            result["hello_bytes"] = len(line)
            result["hello_event"] = hello.get("event")
        except ValueError:
            result["hello_event"] = "unreadable"
        # The wire's stdout must keep being drained, or a chatty engine blocks.
        drain = threading.Thread(target=lambda: [None for _ in proc.stdout], daemon=True)
        drain.start()
        for method in args.requests:
            proc.stdin.write((json.dumps({"id": 100 + len(result), "method": method, "params": {}}) + "\n").encode())
        proc.stdin.flush()
    else:
        # The clock speaks no wire. Ready is the first moment its resident
        # size holds for --settle seconds.
        last, since = None, time.perf_counter()
        while time.perf_counter() - start < 60:
            rss = proc_rss_mb(proc.pid)
            if rss is None:
                break
            if last is not None and abs(rss - last) < 0.5:
                if time.perf_counter() - since >= args.settle:
                    break
            else:
                last, since = rss, time.perf_counter()
            time.sleep(0.1)
        require_running(proc, mode, "before it was ready", stderr_lines, "; is another codeaf still holding this home?")
        result["ready_ms"] = (since - start) * 1000
    result["rss_ready"] = proc_rss_mb(proc.pid)
    time.sleep(args.warm)
    cpu0, wall0, sw0 = proc_cpu_seconds(proc.pid), time.perf_counter(), proc_switches(proc.pid)
    time.sleep(args.idle)
    require_running(proc, mode, "during the idle window", stderr_lines)
    cpu1, wall1, sw1 = proc_cpu_seconds(proc.pid), time.perf_counter(), proc_switches(proc.pid)
    if sw0 is not None and sw1 is not None:
        result["wakeups_s"] = (sw1 - sw0) / (wall1 - wall0)
    result["rss_idle"] = proc_rss_mb(proc.pid)
    result["anon_mb"], result["file_mb"] = proc_split_mb(proc.pid)
    result["hwm_mb"] = proc_hwm_mb(proc.pid)
    result["threads"] = proc_threads(proc.pid)
    if cpu0 is not None and cpu1 is not None:
        result["cpu_pct"] = 100.0 * (cpu1 - cpu0) / (wall1 - wall0)
    result["children"] = []
    for pid, cmd, rss in children_of(proc.pid):
        anon, file = proc_split_mb(pid)
        result["children"].append({"pid": pid, "command": cmd, "rss_mb": round(rss, 1), "anon_mb": anon or 0.0, "file_mb": file or 0.0})
    require_running(proc, mode, "before it could be stopped", stderr_lines)
    if args.goroutines:
        proc.send_signal(signal.SIGQUIT)
    elif mode == "clock":
        # The clock speaks no wire and ignores its stdin, so closing it ended
        # nothing and every run waited out the full timeout below; SIGTERM is
        # the stop it handles (it releases the home's clock lock and leaves).
        proc.terminate()
    else:
        try:
            proc.stdin.close()
        except OSError:
            pass
    try:
        proc.wait(timeout=20)
    except subprocess.TimeoutExpired:
        proc.kill()
        proc.wait()
    time.sleep(0.2)
    reader.join(timeout=2.0)
    if drain is not None:
        drain.join(timeout=2.0)
    close_pipes(proc)
    text = "".join(stderr_lines)
    if args.goroutines:
        result["goroutines"] = census(text)
    if args.inittrace:
        result["inittrace"] = init_costs(text)
    return result


def census(dump):
    """The goroutine count and, per goroutine, the innermost frame of this
    program's own code on its stack (the loop it is parked in), from a Go
    SIGQUIT dump."""
    tops = {}
    total = 0
    for block in re.split(r"\n\n", dump):
        if not re.match(r"goroutine \d+ .*\[([^\]]*)\]:", block.strip()):
            continue
        total += 1
        own = [l for l in block.splitlines()[1:] if l and not l.startswith(("\t", "created by ", "runtime.", "sync.", "internal/", "time.", "os.", "syscall.", "database/sql.", "context.", "net."))]
        if own:
            found = re.match(r"((?:[\w.\-/]+/)?[\w\-]+\.(?:\(\*?[\w\[\]\-]+\)\.)?[\w.\-]+)", own[0])
            name = found.group(1) if found else own[0][:60]
        else:
            name = block.splitlines()[0].split("[", 1)[-1]
        tops[name] = tops.get(name, 0) + 1
    return {"count": total, "by_creator": sorted(tops.items(), key=lambda kv: -kv[1])[:40]}


def init_costs(text):
    rows = []
    for match in re.finditer(r"init ([\w./\-]+) @([\d.]+) ms, ([\d.]+) ms clock, (\d+) bytes, (\d+) allocs", text):
        rows.append({"pkg": match.group(1), "ms": float(match.group(3)), "bytes": int(match.group(4)), "allocs": int(match.group(5))})
    total = {"ms": round(sum(r["ms"] for r in rows), 2), "bytes": sum(r["bytes"] for r in rows), "allocs": sum(r["allocs"] for r in rows), "packages": len(rows)}
    rows.sort(key=lambda r: -r["ms"])
    return {"total": total, "top_ms": rows[:12], "top_bytes": sorted(rows, key=lambda r: -r["bytes"])[:12]}


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--bin", required=True, help="the codeaf binary to measure")
    parser.add_argument("--mode", choices=["version", "app", "clock"], default="app")
    parser.add_argument("--fixture", choices=["empty", "demo"], default="empty")
    parser.add_argument("--demo-bin", default="bin/codeaf-demo-home", help="the demo home seeder")
    parser.add_argument("--catalog", default="", help="a model catalog cache file to seed, dated now, so no engine fetches the listing")
    parser.add_argument("--runs", type=int, default=3)
    parser.add_argument("--restart", action="store_true", help="start and stop the engine once on the home first and wait for its clock to let go of the home, so the measured start is a second start: the embedded helper already extracted, stores already created, and no earlier clock holding the home")
    parser.add_argument("--idle", type=float, default=10.0, help="idle seconds the CPU is averaged over")
    parser.add_argument("--warm", type=float, default=2.0, help="seconds after ready before the idle window opens")
    parser.add_argument("--settle", type=float, default=1.5, help="clock mode: seconds the RSS must hold to count as ready")
    parser.add_argument("--goroutines", action="store_true", help="end each run with SIGQUIT and print the goroutine census")
    parser.add_argument("--inittrace", action="store_true", help="run with GODEBUG=inittrace=1 and report package init cost")
    parser.add_argument("--heap-dir", default="", help="write a heap profile (CODEAF_DIAGNOSTIC_PROFILE_*) into this directory")
    parser.add_argument("--profile-delay", type=int, default=1, help="with --heap-dir: seconds before the CPU window opens; 0 profiles the start itself")
    parser.add_argument("--profile-seconds", type=int, default=0, help="with --heap-dir: the CPU window in seconds (default --idle)")
    parser.add_argument("--request", dest="requests", action="append", default=[], help="app mode: a no-params wire method to send after hello (repeatable)")
    parser.add_argument("--json", action="store_true", help="print every run as JSON")
    args = parser.parse_args()

    binary = os.path.abspath(args.bin)
    runs = []
    for _ in range(args.runs):
        root = make_home(args.fixture, args.demo_bin, args.catalog)
        try:
            env = environment(root)
            runs.append(run_version(binary, env, args) if args.mode == "version" else run_long(binary, env, args, args.mode, root))
        finally:
            shutil.rmtree(root, ignore_errors=True)
    if args.json:
        print(json.dumps(runs, indent=2))
        return
    print(f"{binary}  mode={args.mode} fixture={args.fixture} runs={args.runs} idle={args.idle}s")
    for key in ("ready_ms", "rss_ready", "rss_idle", "anon_mb", "file_mb", "hwm_mb", "cpu_pct", "wakeups_s", "threads"):
        values = [r[key] for r in runs if r.get(key) is not None]
        if values:
            print(f"  {key:10s} median {statistics.median(values):9.2f}   min {min(values):9.2f}   max {max(values):9.2f}")
    last = runs[-1]
    for child in last.get("children", []):
        print(f"  child {child['rss_mb']:.1f} MB (anon {child.get('anon_mb', 0):.1f}, file {child.get('file_mb', 0):.1f})  {child['command']}")
    if "goroutines" in last:
        print(f"  goroutines {last['goroutines']['count']}")
        for name, count in last["goroutines"]["by_creator"]:
            print(f"    {count:4d}  {name}")
    if "inittrace" in last:
        total = last["inittrace"]["total"]
        print(f"  init total {total['ms']} ms, {total['bytes']} bytes, {total['allocs']} allocs, {total['packages']} packages")
        for row in last["inittrace"]["top_ms"]:
            print(f"    {row['ms']:7.2f} ms {row['bytes']:9d} B {row['allocs']:6d} allocs  {row['pkg']}")


if __name__ == "__main__":
    main()
