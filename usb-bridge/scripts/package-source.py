from pathlib import Path
import zipfile, os

root = Path(__file__).resolve().parents[1]
artifacts = root / 'artifacts'
if os.environ.get('XT_CANDIDATE_SOURCE') != str(root):
    raise SystemExit('请使用 Windows 候选入口生成源码包；不允许原地重写')
source = artifacts / 'UsbBridge-Source-CS0.2.2.zip'
support = Path(os.environ['XT_BUILD_SUPPORT']).resolve().parent
with zipfile.ZipFile(source, 'w', zipfile.ZIP_DEFLATED) as archive:
    for name in ('windows-candidate.py', 'windows-build-env.sh'):
        if not (root / 'scripts' / name).is_file():
            archive.write(support / name, 'UsbBridge/scripts/' + name)
    for folder in ('src','scripts','tests','licenses'):
        for path in sorted((root / folder).rglob('*')):
            if not path.is_file() or {'bin','obj','__pycache__'} & set(path.relative_to(root).parts):
                continue
            archive.write(path, Path('UsbBridge') / path.relative_to(root))
    for name in ('global.json','dependencies.lock.json','README.zh-CN.md','TEST-RECORD.md','THIRD-PARTY-NOTICES.md'):
        archive.write(root / name, Path('UsbBridge') / name)
    archive.write(artifacts / 'core-tests.txt', 'UsbBridge/artifacts/core-tests.txt')
