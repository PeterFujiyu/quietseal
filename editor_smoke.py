"""Exercise the installed editor in a real PTY with disposable synthetic data."""
import json
import os
import pathlib
import pty
import select
import signal
import subprocess
import sys
import tempfile
import time


def wait_for(check, description, timeout=10):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if check():
            return
        time.sleep(0.04)
    raise AssertionError(description)


def exercise(binary, env, base, action, *, bare=False, choice=None):
    marker = "SYNTHETIC-QUIETSEAL-" + action
    out = base / ("cipher-" + action)
    stdout = base / "cli-stdout"
    stderr = base / "cli-stderr"
    pid, tty = pty.fork()
    if pid == 0:
        for fd, dst in [(1, stdout), (2, stderr)]:
            f = os.open(dst, os.O_CREAT | os.O_TRUNC | os.O_WRONLY, 0o600)
            os.dup2(f, fd)
            os.close(f)
        args = [] if bare else ["user", "seal", "--out", str(out)]
        os.execve(binary, [binary, *args], env)
    screen = bytearray()
    reaped = False

    def screen_contains(text):
        if select.select([tty], [], [], 0.1)[0]:
            screen.extend(os.read(tty, 16384))
        return text in screen

    try:
        wait_for(lambda: screen_contains(b"message"), "editor did not open the buffer first")
        assert b"Select agent number" not in screen
        if action != "empty":
            os.write(tty, ("i" + marker + "\x1b").encode())
        if action == "interrupt":
            os.write(tty, b":w\r")
            def saved():
                files = list(pathlib.Path(env["TMPDIR"]).glob("quietseal-edit-*/message"))
                return bool(files) and marker.encode() in files[0].read_bytes()
            wait_for(saved, "editor did not save synthetic marker")
            os.kill(pid, signal.SIGTERM)
        else:
            os.write(tty, b":cq\r" if action == "cancel" else b":wq\r")
        if choice is not None:
            wait_for(lambda: screen_contains(b"(q to cancel): "), "no menu after saving")
            assert b"1) default" in screen and b"2) work" in screen
            assert b") pending" not in screen and b") imported" not in screen
            assert not list(pathlib.Path(env["TMPDIR"]).iterdir()), "draft left on disk during selection"
            assert not stdout.read_bytes(), "output before recipient selection"
            os.write(tty, choice + b"\n")
        def exited():
            nonlocal reaped, status
            child, status = os.waitpid(pid, os.WNOHANG)
            reaped = child == pid
            return reaped
        status = 0
        wait_for(exited, "CLI did not exit")
        assert (os.waitstatus_to_exitcode(status) == 0) == (action == "save")
        if bare:
            out = stdout
            assert bool(out.read_bytes()) == (action == "save")
        else:
            assert out.exists() == (action == "save")
        assert marker.encode() not in stdout.read_bytes() + stderr.read_bytes()
    finally:
        if not reaped:
            os.kill(pid, signal.SIGKILL)
            os.waitpid(pid, 0)
        os.close(tty)
    # All user editor home, XDG and temp locations in this test start empty.
    # Check before creating plaintext for the independent round-trip assertion.
    for key in ["HOME", "TMPDIR", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME"]:
        assert not list(pathlib.Path(env[key]).iterdir()), (action, key)
    for path in base.rglob("*"):
        if path.is_file():
            assert marker.encode() not in path.read_bytes(), (action, path.name)
    return out, marker


def main():
    binary = str(pathlib.Path(sys.argv[1]).resolve())
    with tempfile.TemporaryDirectory() as tmp:
        base = pathlib.Path(tmp)
        env = dict(os.environ, TERM="xterm", QUIETSEAL_HOME=str(base / "client"))
        for key in ["HOME", "TMPDIR", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME"]:
            p = base / key
            p.mkdir(mode=0o700)
            env[key] = str(p)
        cloud = dict(env, QUIETSEAL_HOME=str(base / "cloud"))
        def run(args, environment, data=b""):
            return subprocess.run([binary] + args, input=data, env=environment, capture_output=True, check=True)
        def expect_pair_hint():
            master, slave = pty.openpty()
            try:
                result = subprocess.run([binary], stdin=slave, stdout=subprocess.PIPE,
                                        stderr=subprocess.PIPE, env=env, timeout=3)
                assert result.returncode and not result.stdout and b"user pair-start" in result.stderr
            finally:
                os.close(master)
                os.close(slave)
        expect_pair_hint()
        result = run(["agent", "init"], cloud)
        pub = base / "agent.pub"
        pub.write_bytes(result.stdout)
        pin = result.stderr.decode("ascii").split()[1]
        imported = {"version": 1, "default": "imported", "agents": [{
            "alias": "imported", "invite": result.stdout.decode().strip(), "fingerprint": pin}]}
        run(["user", "import"], env, json.dumps(imported).encode())
        expect_pair_hint()
        run(["user", "pair-start", "--agent", "pending", "--invite", str(pub), "--fingerprint", pin], env)
        expect_pair_hint()
        req = run(["user", "pair-start", "--agent", "default", "--invite", str(pub), "--fingerprint", pin], env)
        proof = run(["agent", "respond"], cloud, req.stdout)
        run(["user", "pair-finish", "--agent", "default"], env, proof.stdout)
        run(["user", "select", "--agent", "default"], env)
        for action in ["save", "cancel", "interrupt"]:
            out, marker = exercise(binary, env, base, action)
            if action == "save":
                received = base / "opened"
                result = run(["agent", "open", "--in", str(out), "--out", str(received)], cloud)
                assert not result.stdout and not result.stderr
                assert received.read_bytes() == (marker + "\n").encode()
                received.unlink()
            print(action + ": editor residue checks passed")

        def round_trip(destination, choice=None):
            cipher, marker = exercise(binary, env, base, "save", bare=True, choice=choice)
            received = base / "opened"
            run(["agent", "open", "--in", str(cipher), "--out", str(received)], destination)
            assert received.read_bytes() == (marker + "\n").encode()
            received.unlink()

        run(["user", "select", "--agent", "imported"], env)
        round_trip(cloud)  # Only one paired recipient; saved default is unverified.
        help_text = run(["--help"], env).stdout
        piped = subprocess.run([binary], input=b"synthetic piped input", capture_output=True,
                               env=env, timeout=3, check=True)
        assert piped.stdout == help_text and not piped.stderr

        work = dict(env, QUIETSEAL_HOME=str(base / "work-cloud"))
        result = run(["agent", "init"], work)
        pin = result.stderr.decode("ascii").split()[1]
        req = run(["user", "pair-start", "--agent", "work", "--invite", "-", "--fingerprint", pin],
                  env, result.stdout)
        proof = run(["agent", "respond"], work, req.stdout)
        run(["user", "pair-finish", "--agent", "work"], env, proof.stdout)
        round_trip(work, b"2")  # Unverified saved default must not skip the menu.
        run(["user", "select", "--clear"], env)
        round_trip(cloud, b"1")
        exercise(binary, env, base, "menu-cancel", bare=True, choice=b"q")
        exercise(binary, env, base, "menu-cancel", bare=True, choice=b"")
        exercise(binary, env, base, "empty", bare=True)
        exercise(binary, env, base, "cancel", bare=True)
        run(["user", "select", "--agent", "work"], env)
        round_trip(work)  # Explicit verified default, no prompt.
        print("Bare command: pairing hints, edit-first routing, cancellation, pipe and round trips passed.")


if __name__ == "__main__":
    main()
