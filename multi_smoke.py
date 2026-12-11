"""Exercise the installed command interface against old and new agents."""
import json
import os
import pathlib
import pty
import subprocess
import sys
import tempfile


def main():
    new, old = map(os.path.abspath, sys.argv[1:])
    with tempfile.TemporaryDirectory() as tmp:
        root = pathlib.Path(tmp)
        def call(exe, home, args, data=b"", ok=True):
            result = subprocess.run([exe, *args], input=data, capture_output=True,
                                    env=dict(os.environ, QUIETSEAL_HOME=str(root / home)))
            assert (result.returncode == 0) == ok, (args, result.stderr)
            return result.stdout, result.stderr

        def user(args, data=b"", ok=True, home="user", exe=new):
            return call(exe, home, ["user", *args], data, ok)[0]

        agents = {}
        for alias, exe in [("default", old), ("work", new)]:
            invite, info = call(exe, alias, ["agent", "init"])
            agents[alias] = invite, info.split()[1].decode(), exe

        # A new client can finish the old client's in-flight pairing.
        invite, pin, _ = agents["default"]
        req = user(["pair-start", "--invite", "-", "--fingerprint", pin], invite, exe=old)
        proof = call(old, "default", ["agent", "respond"], req)[0]
        user(["pair-finish"], proof)
        # Another user has an already-completed v0.1.0 pin. No re-pairing.
        req = user(["pair-start", "--invite", "-", "--fingerprint", pin], invite, home="legacy", exe=old)
        proof = call(old, "default", ["agent", "respond"], req)[0]
        user(["pair-finish"], proof, home="legacy", exe=old)
        assert b"paired" in user(["list"], home="legacy")
        wire = user(["seal", "--stdin"], b"legacy", home="legacy")
        call(old, "default", ["agent", "open", "--out", str(root / "legacy-open")], wire)
        assert (root / "legacy-open").read_bytes() == b"legacy"

        invite, pin, _ = agents["work"]
        account = {"alias": "work", "invite": invite.decode().strip(), "fingerprint": pin}
        def imp(rows, ok=True):
            cfg = json.dumps({"version": 1, "agents": rows}).encode()
            user(["import"], cfg, ok)
        imp([account])
        pre = (root / "user/user/pair.json").read_bytes()
        for rows in [[account, account], [dict(account, alias="unexpected"), dict(account,alias="default")],
                     [dict(account, fingerprint="0"*64)], [dict(account, paired=True)]]:
            imp(rows, False)
            assert (root / "user/user/pair.json").read_bytes() == pre
        user(["seal", "--stdin"], b"ambiguous", False)
        user(["seal", "--agent", "work", "--stdin"], b"unpaired", False)
        req = user(["pair-start", "--agent", "work", "--fingerprint", pin])
        proof = call(new, "work", ["agent", "respond"], req)[0]
        user(["pair-finish", "--agent", "work"], proof)
        for alias, other in [("default", "work"), ("work", "default")]:
            message = ("中文合成 " + alias).encode() + bytes([0,255])
            wire = user(["seal", "--agent", alias, "--stdin"], message)
            path = root / ("received-" + alias)
            call(agents[other][2], other, ["agent", "open", "--out", str(path)], wire, False)
            assert not path.exists()
            call(agents[alias][2], alias, ["agent", "open", "--out", str(path)], wire)
            assert path.read_bytes() == message

        # Interactive selection uses the controlling terminal; data comes from file.
        path = root / "menu.age"
        pid, terminal = pty.fork()
        if pid == 0:
            os.execve(new, [new, "user", "seal", "--file", str(root / "received-work"), "--out", str(path)],
                      dict(os.environ, QUIETSEAL_HOME=str(root / "user")))
        os.write(terminal, b"2\n")
        _, status = os.waitpid(pid,0)
        os.close(terminal)
        assert os.waitstatus_to_exitcode(status) == 0
        call(new,"work",["agent","open","--out",str(root/"menu.out")],path.read_bytes())
        assert (root/"menu.out").read_bytes()==(root/"received-work").read_bytes()

        user(["select", "--agent", "work"])
        wire = user(["seal", "--stdin"], b"explicit default")
        call(new, "work", ["agent", "open", "--out", str(root / "default-open")], wire)
        doc = json.loads(user(["export"]))
        assert doc["default"] == "work"
        for item in doc["agents"]:
            assert set(item) == {"alias", "fingerprint", "invite"}
        user(["import"],json.dumps(doc).encode(),home="fresh")
        user(["seal", "--stdin"],b"unverified",False,home="fresh")
        user(["select", "--clear"])
        user(["seal", "--stdin"], b"ambiguous", False)
        print("Legacy pairing, multi-agent selection, import/export and isolation passed.")


if __name__ == "__main__":
    main()

