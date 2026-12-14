#!/usr/bin/env python3
"""Remove only the explicitly approved caches and old USB-lock build outputs."""
import json
import os
import pathlib
import re
import shutil
import time

SITE=pathlib.Path(__file__).resolve().parents[1]
CACHES=[pathlib.Path('/tmp')/name for name in ['assist-go-cache','xtmesh-mac-gocache','paid-print-go-cache']]
OLD=re.compile(r'UsbBridge-.*-Setup-CS0\.(?:1\.0|2\.[0-7])\.exe$')

def main():
    # When running on the host as root, refuse cleanup during an active build.
    active=[]
    for proc in pathlib.Path('/proc').iterdir():
        if not proc.name.isdigit() or int(proc.name)==os.getpid():continue
        try:
            args=(proc/'cmdline').read_bytes().split(b'\0');binary=pathlib.Path(os.fsdecode(args[0])).name
            if binary in ('go','dotnet') and any(x in args[1:] for x in (b'build',b'publish',b'test',b'run')):active.append(int(proc.name))
            if binary.startswith('wine') and any(b'ISCC' in x for x in args[1:]):active.append(int(proc.name))
        except (OSError,IndexError):pass
    if active:raise SystemExit('检测到构建任务，暂不清理，进程：'+str(active))
    refs=json.loads(pathlib.Path('/tmp/usb-active-downloads.json').read_text())
    plan=[]
    for file in (SITE/'downloads').iterdir():
        if file.is_file() and OLD.search(file.name) and file.name not in refs:plan.append(file)
    for file in (SITE/'usb-bridge/artifacts').iterdir():
        if file.is_file() and OLD.search(file.name):plan.append(file)
    plan+=CACHES+[SITE/'usb-bridge/publish']
    result={'at':int(time.time()),'deleted':[],'blocked':[],'bytes_removed':0}
    for path in plan:
        if not path.exists():continue
        if path.is_symlink():
            result['blocked'].append({'path':str(path),'reason':'symlink; skipped'});continue
        size=sum(p.stat().st_size for p in path.rglob('*') if p.is_file() and not p.is_symlink()) if path.is_dir() else path.stat().st_size
        try:
            if path.is_dir():shutil.rmtree(path)
            else:path.unlink()
            result['deleted'].append({'path':str(path),'bytes':size});result['bytes_removed']+=size
        except OSError as error:result['blocked'].append({'path':str(path),'reason':str(error),'bytes_before':size})
    # Keep an audit outside any cleaned directory.
    report=SITE/'_dev'/('cleanup-builds-'+time.strftime('%Y%m%d-%H%M%S')+'.json')
    report.write_text(json.dumps(result,ensure_ascii=False,indent=2)+'\n')
    print('已删除 '+str(len(result['deleted']))+' 项，文件总大小约 '+str(round(result['bytes_removed']/1024**3,2))+' GiB')
    print('权限或占用阻塞 '+str(len(result['blocked']))+' 项；记录：'+str(report))
    for row in result['blocked']:print('未删除：'+row['path'])

if __name__=='__main__':main()
