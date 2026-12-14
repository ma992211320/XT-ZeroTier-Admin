#!/usr/bin/env python3
"""Router release entry and isolated USB Windows candidate preparation; never fabricates signing keys."""
import argparse
import os
import pathlib
import subprocess
import sys

SITE=pathlib.Path(__file__).resolve().parents[1]

def run(args,**kwargs):
    print('执行：'+' '.join(map(str,args)),flush=True)
    subprocess.run(list(map(str,args)),check=True,**kwargs)

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('software',choices=['router','usb-bridge','xtbox-native'])
    parser.add_argument('--source',type=pathlib.Path,help='完整待发布源码目录（新版本须显式指定）')
    parser.add_argument('--output',type=pathlib.Path,help='新的独立 Windows 候选目录，不是正式 downloads')
    parser.add_argument('--check',action='store_true',help='仅检查权限和工具，不构建或发布')
    parser.add_argument('--version',help='已准备源码的版本号')
    parser.add_argument('--resume',type=pathlib.Path,help='继续已有构建，避免重复提交')
    args=parser.parse_args()
    if args.software=='router':
        source=args.source or SITE/'_dev/router-1.1.11'
        for key in ['router-release-key.php','router-feed-key.php']:
            if not os.access(SITE/'config'/key,os.R_OK):raise SystemExit('发布阻塞：签名密钥不可读：'+key)
        if not os.access(SITE/'downloads/router',os.W_OK):raise SystemExit('发布阻塞：正式源目录不可写')
        if not args.check:run([sys.executable,source/'publish_stable.py'])
    elif args.software=='xtbox-native':
        if args.source is None or not args.version:raise SystemExit('XT盒子原生版须提供完整构建任务 --source 和 --version')
        if args.check:
            run([sys.executable,'-m','py_compile',SITE/'build-relay/pipeline.py',SITE/'build-relay/verify-xtbox-result.py'])
        else:
            command=[sys.executable,SITE/'build-relay/pipeline.py','--policy',SITE/'build-relay/policies/xtbox-native.json','--source',args.source,'--version',args.version]
            if args.resume:command.extend(['--resume',args.resume])
            run(command)
    else:
        if args.source is None:raise SystemExit('USB 锁源码有多个版本，请用 --source 明确指定待发布版本')
        source=args.source.resolve()
        command=[sys.executable,SITE/'scripts/windows-candidate.py','--source',source,'--entry','scripts/publish-box.sh']
        if args.output is not None:command.extend(['--output',args.output])
        if args.check:command.append('--check')
        run(command)
    print('完成。')

if __name__=='__main__':main()
