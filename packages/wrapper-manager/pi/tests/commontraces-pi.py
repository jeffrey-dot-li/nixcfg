"""Check commontraces skill discovery through a real Pi RPC session.

  python3 tests/commontraces-pi.py <pi wrapper binary>

Uses a throwaway config/home/project and no model calls; the wrapper installs
the managed upstream `pi-commontraces` package. It checks that:
  - the extension command /commontraces is registered and the packaged skill
    `commontraces` is NOT offered at startup (default off), while the manifest's
    always-listed skills (pr-shepherd, ...) still are;
  - /commontraces status says off;
  - /commontraces on reloads and the skill command appears;
  - /commontraces off reloads and it disappears again.
"""
import json
import os
import queue
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path

wrapper = Path(sys.argv[1]).resolve()

with tempfile.TemporaryDirectory(prefix="pi-commontraces-runtime-") as scratch:
    scratch = Path(scratch)
    home, config, project, state = (scratch / n for n in ("home", "config", "project", "state"))
    for directory in (home, config, project, state):
        directory.mkdir()
    # A hand-installed copy of the upstream package is replaced by the managed one.
    (config / "settings.json").write_text(json.dumps({"packages": ["git:github.com/MonliH/commontraces@main"]}))
    env = {**os.environ, "HOME": str(home), "PI_CODING_AGENT_DIR": str(config), "XDG_STATE_HOME": str(state)}
    proc = subprocess.Popen(
        [str(wrapper), "--mode", "rpc", "--no-context-files"],
        cwd=project,
        env=env,
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    events = queue.Queue()
    threading.Thread(target=lambda: [events.put(line) for line in proc.stdout], daemon=True).start()
    stderr_lines = []
    threading.Thread(target=lambda: [stderr_lines.append(line) for line in proc.stderr], daemon=True).start()
    counter = [0]

    def rpc(payload, timeout=60):
        counter[0] += 1
        ident = payload.setdefault("id", f"r{counter[0]}")
        proc.stdin.write(json.dumps(payload) + "\n")
        proc.stdin.flush()
        notes, deadline = [], time.time() + timeout
        while time.time() < deadline:
            try:
                event = json.loads(events.get(timeout=0.5))
            except Exception:
                continue
            if event.get("method") == "notify":
                notes.append(event.get("message", ""))
            if event.get("id") == ident:
                return event, notes
        raise AssertionError(f"no response to {payload}; notifications={notes}; stderr={stderr_lines[-10:]}")

    def commands():
        response, _ = rpc({"type": "get_commands"})
        assert response.get("success"), response
        return [command["name"] for command in response["data"]["commands"]]

    def wait_for_skill(present):
        deadline = time.time() + 15
        while time.time() < deadline:
            names = commands()
            if ("skill:commontraces" in names) == present:
                return names
            time.sleep(0.2)
        raise AssertionError(f"skill:commontraces present={present} not reached; commands={names}")

    try:
        names = commands()
        assert "commontraces" in names, f"extension command missing: {names}"
        assert "skill:commontraces" not in names, f"commontraces skill offered while off: {names}"
        assert "skill:pr-shepherd" in names, f"always-listed packaged skills missing: {names}"
        packages = [p if isinstance(p, str) else p.get("source", "") for p in json.loads((config / "settings.json").read_text())["packages"]]
        assert not any("github.com/MonliH/commontraces" in p for p in packages), packages
        assert any("pi-commontraces-" in p for p in packages), packages
        print("PASS: default off; extension command present; other packaged skills still load")

        _, notes = rpc({"type": "prompt", "message": "/commontraces status"})
        assert any("is off for this session (default)" in note for note in notes), notes

        rpc({"type": "prompt", "message": "/commontraces on"})
        wait_for_skill(True)
        _, notes = rpc({"type": "prompt", "message": "/commontraces status"})
        assert any("is on for this session (the skill is loaded)" in note for note in notes), notes
        print("PASS: /commontraces on reloads and loads skill:commontraces")

        rpc({"type": "prompt", "message": "/commontraces off"})
        wait_for_skill(False)
        print("PASS: /commontraces off reloads and unloads skill:commontraces")
    finally:
        proc.stdin.close()
        try:
            proc.wait(timeout=5)
        except Exception:
            proc.kill()
            proc.wait(timeout=5)
