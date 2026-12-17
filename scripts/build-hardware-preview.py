"""Link the opt-in Windows client, then append the verified local runtime."""
from pathlib import Path
import hashlib, json, os, re, shutil, subprocess, sys, zipfile

archive = Path(sys.argv[1]).resolve()
digest = hashlib.sha256(archive.read_bytes()).hexdigest()
if digest != Path(str(archive)+'.sha256').read_text().split()[0]:
    raise ValueError('runtime SHA256 mismatch')
work = Path('.debug/work')
work.mkdir(parents=True,exist_ok=True)
exe = work/'preview.exe'
pkg = 'github.com/Nwflower/reims-go/internal/cli'
flags = f'-s -w -H windowsgui -X {pkg}.previewSize={archive.stat().st_size} -X {pkg}.previewSHA={digest}'
with zipfile.ZipFile(archive) as z:
    commit = json.loads(z.read('manifest.json'))['commit']
if not re.fullmatch(r'[A-Za-z0-9_-]+', commit):
    raise ValueError('invalid preview commit')
flags += f' -X {pkg}.previewCommit={commit}'
subprocess.run(['go','build','-trimpath','-tags','desktop,production,hardwarepreview','-ldflags',flags,'-o',exe,'.'],check=True)
out = archive.with_name(sys.argv[2] if len(sys.argv) > 2 else 'Reims-Hardware-Preview.exe')
tmp = out.with_suffix('.partial')
with tmp.open('wb') as dst:
    for src in (exe,archive):
        with src.open('rb') as f:
            shutil.copyfileobj(f,dst)
os.replace(tmp,out)
print(out,hashlib.sha256(out.read_bytes()).hexdigest())
