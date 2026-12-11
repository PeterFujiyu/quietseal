"""Test manager installation and uninstall choices with a synthetic release."""
import hashlib
import os
import pathlib
import pty
import shutil
import subprocess
import sys
import tempfile


def main():
    with tempfile.TemporaryDirectory() as tmp:
        base = pathlib.Path(tmp)
        assets, fake, home = [base / n for n in ("assets","bin","home")]
        for p in (assets,fake,home):
            p.mkdir(mode=0o700)
        binary = pathlib.Path(sys.argv[1]).resolve()
        script = pathlib.Path("install-quietseal.sh").resolve()
        dest = home / ".local/bin/quietseal"
        env = dict(os.environ, HOME=str(home), SHELL="/bin/bash", QUIETSEAL_HOME=str(home/"state"),
                   XDG_CONFIG_HOME=str(home/"cfg"), ASSETS=str(assets),
                   PATH=f"{fake}:{home}/.local/bin:{os.environ['PATH']}")
        env.pop("ZDOTDIR",None)
        gh = fake / "gh"
        gh.write_text("""#!/bin/sh
set -eu
case "$2" in
  view) echo v0.2.0 ;;
  download)
    test "$3" = v0.2.0 && test "$5" = PeterFujiyu/quietseal
    test "$6" = -p && test "$8" = -O
    cp "$ASSETS/$7" "$9"
    ;;
  *) exit 1 ;;
esac
""")
        gh.chmod(0o700)
        def run(args, data=b"", ok=True):
            r = subprocess.run(args,input=data,env=env,capture_output=True)
            assert (r.returncode == 0) == ok,(args,r.stderr)
            return r
        invite = run([binary,"agent","init"]).stdout
        (assets/"agent.invite").write_bytes(invite)
        (assets/"install-quietseal.sh").write_bytes(script.read_bytes())
        asset = assets / "quietseal-linux-amd64"
        shutil.copyfile(binary,asset)
        def manifest():
            lines = []
            for name in ("agent.invite","install-quietseal.sh",asset.name):
                lines.append(hashlib.sha256((assets/name).read_bytes()).hexdigest()+"  "+name+"\n")
            (assets/"SHA256SUMS").write_text("".join(lines))
        manifest()
        manager = dest / "quietseal-manager"
        def install():
            run(["bash",script])
            assert (dest/"quietseal").read_bytes()==binary.read_bytes()
            assert (home/".local/bin/qs").is_symlink()
            assert (home/".bashrc").read_text().count("# quietseal installer: PATH")==1
        install()
        # Download the manager from the release on update.
        with (assets/"install-quietseal.sh").open("a") as f:
            f.write("\n# Synthetic manager update\n")
        manifest()
        run([manager,"update"])
        assert manager.read_bytes()==(assets/"install-quietseal.sh").read_bytes()
        previous = [(dest/n).read_bytes() for n in ("quietseal","quietseal-manager","agent.invite",".installed-by-quietseal")]
        asset.write_bytes(b"corrupt")
        run([manager,"update"],ok=False)
        assert previous==[(dest/n).read_bytes() for n in ("quietseal","quietseal-manager","agent.invite",".installed-by-quietseal")]
        shutil.copyfile(binary,asset)

        userdir = home/"state/user"
        private = home/"state/agent/identity"
        key_before = private.read_bytes()
        userdir.mkdir(mode=0o700)
        saved = userdir/"keep.age"
        saved.write_text("synthetic saved ciphertext")
        pair = userdir/"pair.json"
        def check(purged):
            assert pair.exists() != purged and saved.exists() and private.read_bytes()==key_before
            assert not dest.exists() and not os.path.lexists(home/".local/bin/qs")
            assert not os.path.lexists(home/".local/bin/quietseal-manager")
            assert "# quietseal installer: PATH" not in (home/".bashrc").read_text()
        for args,answer,purged in [([],None,False),(["--nopurge"],None,False),(["--purge"],None,True),
                                   ([],b"\n",False),([],b"y\n",True)]:
            if not manager.exists():
                install()
            pair.write_text("synthetic pairing fixture")
            if answer is None:
                run([manager,"uninstall",*args])
            else:
                pid,fd = pty.fork()
                if pid==0:
                    os.execve(manager,[str(manager),"uninstall"],env)
                prompt=b""
                while b"[y/N]" not in prompt:
                    prompt+=os.read(fd,1024)
                os.write(fd,answer)
                _,status=os.waitpid(pid,0)
                os.close(fd)
                assert os.waitstatus_to_exitcode(status)==0
            check(purged)
        print("Single-asset install/update, checksum rejection and five uninstall modes passed.")


if __name__=="__main__":
    main()

