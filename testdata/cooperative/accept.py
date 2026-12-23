"""Black-box acceptance for the normal Go executable; no test-only binary flags."""
from pathlib import Path
import hashlib, json, os, subprocess, sys, tempfile

exe = str(Path(sys.argv[1]).resolve(strict=True))
# An optional scratch parent allows a local Linux filesystem, e.g. /dev/shm.
parent = str(Path(sys.argv[2]).resolve(strict=True)) if len(sys.argv) == 3 else None
checks = 0
with tempfile.TemporaryDirectory(dir=parent) as tmp:
    base = Path(tmp)
    home = base / "profile"
    home.mkdir(mode=0o700)
    env = dict(os.environ, HOME=str(home), USERPROFILE=str(home))
    root = home / "workspaces"
    ctrl = home / ".wkeep-cooperative-v1"
    def call(args, code, state, **expect):
        global checks
        p = subprocess.run([exe, "cooperative", *map(str,args), "--json"], env=env,
                           capture_output=True, check=False, timeout=10)
        assert p.returncode == code and not p.stderr, (p.returncode, p.stdout, p.stderr)
        r = json.loads(p.stdout)
        assert r["state"] == state and r["schema"] == "wkeep.cooperative.result.v1", r
        assert r["hub_binding"] == "unconfigured" and r["preserve"] is True, r
        assert r["execution_permitted"] is False and r["apply_available"] is False, r
        for k,v in expect.items(): assert r[k] == v, r
        checks += 1
    def w(verb, id, code, state, **expect): call([verb,"--work-id",id],code,state,**expect)
    def signature(p):
        s = p.stat()
        return hashlib.sha256(p.read_bytes()).hexdigest(),s.st_size,s.st_mtime_ns,s.st_ino

    existing=home/"existing"
    existing.mkdir()
    marker=existing/"unrelated"; marker.write_text("keep me",encoding="utf8")
    sig=signature(marker)
    call(["init","--root",existing],3,"unknown")
    assert not ctrl.exists() and sig==signature(marker)
    w("status","one",3,"unknown"); assert not ctrl.exists()
    call(["plan","--root",root],0,"would-initialize");assert not root.exists() and not ctrl.exists()
    call(["init","--root",root],0,"initialized")
    call(["init","--root",root],3,"unknown")
    ledger=root/"control"/"begin.journal"
    loc=ctrl/"selection.json"; sel_sig=signature(loc)
    original=signature(ledger)
    w("status","one",0,"not-recorded"); assert signature(ledger)==original
    w("register","one",0,"recorded",durable_stage="bound-unresolved")
    bound=signature(ledger);kids=list((root/"pool").iterdir());assert len(kids)==1 and kids[0].name=="work-one"
    kid_sig=kids[0].stat().st_ino
    w("status","one",0,"recorded",durable_stage="bound-unresolved")
    w("register","one",0,"recorded",replayed=True,durable_stage="bound-unresolved")
    assert signature(ledger)==bound and kid_sig==kids[0].stat().st_ino and len(list((root/"pool").iterdir()))==1
    w("register","../one",2,"unknown"); w("apply","one",2,"unknown");w("run","one",2,"unknown")
    orphan=root/"pool"/"work-orphan";orphan.mkdir()
    w("status","orphan",3,"unknown");w("register","orphan",3,"unknown")
    assert signature(ledger)==bound and orphan.is_dir()
    fence=root/"control"/"begin.fence";retained=fence.with_suffix(".retained")
    fence.rename(retained);fence.touch(mode=0o600)
    w("status","one",3,"unknown");w("register","two",3,"unknown")
    assert signature(ledger)==bound
    # Restoring the identical fixture fence is safe; never exercise a production root.
    fence.unlink();retained.rename(fence)
    with ledger.open("ab") as f: f.write(b"partial")
    damaged=signature(ledger)
    w("status","one",3,"unknown");w("register","two",3,"unknown")
    assert signature(ledger)==damaged and not (root/"pool"/"work-two").exists()
    assert signature(loc)==sel_sig and signature(marker)==sig
print(json.dumps({"real_subprocess_checks":checks,"result":"pass","start_or_delete_via_product":False}))
