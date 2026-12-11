"""Exercise the installed editor in a real PTY with disposable synthetic data."""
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


def exercise(binary, env, base, action):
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
        os.execve(binary, [binary, "user", "seal", "--out", str(out)], env)
    screen = bytearray()
    reaped = False

    def editor_ready():
        if select.select([tty], [], [], 0.1)[0]:
            screen.extend(os.read(tty, 16384))
        return b"message" in screen

    try:
        wait_for(editor_ready, "editor did not open the buffer")
        os.write(tty, ("i" + marker + "\x1b").encode())
        if action == "interrupt":
            os.write(tty, b":w\r")
            def saved():
                files = list(pathlib.Path(env["TMPDIR"]).glob("quietseal-edit-*/message"))
                return bool(files) and marker.encode() in files[0].read_bytes()
            wait_for(saved, "editor did not save synthetic marker")
            os.kill(pid, signal.SIGTERM)
        else:
            os.write(tty, b":wq\r" if action == "save" else b":cq\r")
        def exited():
            nonlocal reaped, status
            child, status = os.waitpid(pid, os.WNOHANG)
            reaped = child == pid
            return reaped
        status = 0
        wait_for(exited, "CLI did not exit")
        assert (os.waitstatus_to_exitcode(status) == 0) == (action == "save")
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
        result = run(["agent", "init"], cloud)
        pub = base / "agent.pub"
        pub.write_bytes(result.stdout)
        pin = result.stderr.decode("ascii").split()[1]
        req = run(["user", "pair-start", "--invite", str(pub), "--fingerprint", pin], env)
        proof = run(["agent", "respond"], cloud, req.stdout)
        run(["user", "pair-finish"], env, proof.stdout)
        for action in ["save", "cancel", "interrupt"]:
            out, marker = exercise(binary, env, base, action)
            if action == "save":
                received = base / "opened"
                result = run(["agent", "open", "--in", str(out), "--out", str(received)], cloud)
                assert not result.stdout and not result.stderr
                assert received.read_bytes() == (marker + "\n").encode()
                received.unlink()
            print(action + ": editor residue checks passed")


if __name__ == "__main__":
    main()
