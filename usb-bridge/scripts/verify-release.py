from pathlib import Path
import json, hashlib, struct, zipfile, os

root = Path(__file__).resolve().parents[1]
artifacts = root / 'artifacts'
assert 'PASS:' in (artifacts / 'core-tests.txt').read_text()
assert 'NOT EXECUTED:' in (artifacts / 'core-tests.txt').read_text()
lock = json.loads((root / 'dependencies.lock.json').read_text())
for item in lock:
    if item['algorithm'] == 'sha256':
        assert hashlib.sha256((root / 'vendor' / item['file']).read_bytes()).hexdigest() == item['digest']
for role, title in [('HOST','Host'), ('CLIENT','Client')]:
    publish = root / 'publish' / role
    assert (publish / ('UsbBridge-' + role + '.exe')).exists()
    data = (publish / ('UsbBridge-' + role + '.exe')).read_bytes()
    assert data[:2] == b'MZ'
    pe = struct.unpack_from('<I', data, 0x3c)[0]
    assert data[pe:pe+4] == b'PE\0\0' and struct.unpack_from('<H', data, pe+4)[0] == 0x8664
    for required in ('windows.ps1', 'coreclr.dll', 'PresentationFramework.dll', 'System.IO.Pipes.AccessControl.dll', 'Microsoft.Extensions.Hosting.WindowsServices.dll', 'TEST-RECORD.md'):
        assert (publish / required).exists(), required
    config = json.loads((publish / ('UsbBridge-' + role + '.runtimeconfig.json')).read_text())
    assert len(config['runtimeOptions']['includedFrameworks']) == 3
    assert all(f['version'] == '10.0.14' for f in config['runtimeOptions']['includedFrameworks'])
    assert not list(publish.rglob('*.pfx'))
    log = (artifacts / ('installer-' + role + '.txt')).read_text(errors='replace')
    assert 'Successful compile' in log and 'windows.ps1' in log and 'LICENSE' in log
    installer = artifacts / ('UsbBridge-' + title + '-Setup-CS0.2.2.exe')
    assert installer.stat().st_size > 30_000_000 and installer.read_bytes()[:2] == b'MZ'
    print(installer.name, installer.stat().st_size, hashlib.sha256(installer.read_bytes()).hexdigest())
source = artifacts / 'UsbBridge-Source-CS0.2.2.zip'
with zipfile.ZipFile(source) as archive:
    assert archive.testzip() is None
    for name in archive.namelist():
        relative = Path(name).relative_to('UsbBridge')
        assert not relative.is_absolute() and '..' not in relative.parts
        file = root / relative
        if relative.as_posix() in ('scripts/windows-candidate.py', 'scripts/windows-build-env.sh') and not file.is_file():
            support = Path(os.environ['XT_BUILD_SUPPORT']).resolve().parent
            file = support / relative.name
        assert file.is_file() and archive.read(name) == file.read_bytes(), name
    assert 'UsbBridge/src/UsbBridge.Desktop/Service.cs' in archive.namelist()
    assert not any(n.endswith(('.pfx','.dat')) for n in archive.namelist())
print('PASS: A/B Windows x64 artifacts, bundled runtimes, fixed vendor hashes, compiler logs and source ZIP integrity')
print('Windows installation, driver load and physical USB compatibility remain NOT EXECUTED')
