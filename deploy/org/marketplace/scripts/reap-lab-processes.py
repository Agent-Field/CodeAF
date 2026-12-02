#!/usr/bin/env python3
"""Reap the lab job's detached children because the builder's init is sleep."""

import ctypes
import os
import subprocess
import sys
import time

PR_SET_CHILD_SUBREAPER = 36
libc = ctypes.CDLL(None, use_errno=True)
if libc.prctl(PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0) != 0:
    raise OSError(ctypes.get_errno(), "Could not register the lab child reaper.")
result = subprocess.run(sys.argv[1:], check=False)
deadline = time.monotonic() + 10
while time.monotonic() < deadline:
    try:
        child, _ = os.waitpid(-1, os.WNOHANG)
    except ChildProcessError:
        break
    if not child:
        time.sleep(0.1)
else:
    print("A lab job child remained after the command exited.", file=sys.stderr)
    sys.exit(1)
sys.exit(result.returncode)
