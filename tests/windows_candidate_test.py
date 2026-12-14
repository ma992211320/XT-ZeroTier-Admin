"""Safety regression tests for candidate orchestration. No compiler is executed."""
import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import struct
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.dont_write_bytecode = True
SITE = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location('windows_candidate', SITE / 'scripts/windows-candidate.py')
candidate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(candidate)


class CandidateTests(unittest.TestCase):
    def test_mesh_beta_requires_explicit_version_and_separate_filename(self):
        self.assertEqual(candidate.expected_packages(Path('/unused'), 'pinming-remote', 'publish-meshhelper.sh', ['CS1.3.0']),
                         {'测试版-XT组网助手-Setup-CS1.3.0.exe'})
        for arguments in (['1.3.0'], ['CS1.3.0', 'extra']):
            with self.assertRaises(ValueError):
                candidate.expected_packages(Path('/unused'), 'pinming-remote', 'publish-meshhelper.sh', arguments)

    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.source = self.root / 'pinming-projects'
        self.source.mkdir()

    def test_rejects_live_downloads_and_symlink_alias(self):
        live = self.root / 'site/downloads'
        live.mkdir(parents=True)
        alias = self.root / 'alias'
        alias.symlink_to(live, target_is_directory=True)
        with patch.object(candidate, 'SITE', live.parent):
            for output in (live / 'new', alias / 'new'):
                with self.assertRaises(ValueError):
                    candidate.validate_output(output, self.source)

    def test_rejects_existing_and_overlapping_output(self):
        for output in (self.source, self.source / 'nested', self.root):
            with self.assertRaises(ValueError):
                candidate.validate_output(output, self.source)

    def test_inventory_omits_stale_build_outputs(self):
        for name in ('bin/old.exe', 'installer/Output/old.exe', 'src/obj/assets.json', 'cmd/a.syso', 'src/new.go'):
            path = self.source / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text('fixture')
        self.assertEqual(set(candidate.inventory(self.source)), {'src/new.go'})

    def test_inventory_rejects_external_symlinks(self):
        (self.source / 'external').symlink_to(self.root, target_is_directory=True)
        with self.assertRaises(ValueError):
            candidate.inventory(self.source)

    def test_worker_rejects_output_redirection(self):
        work = self.root / 'candidate/source'
        work.mkdir(parents=True)
        (work.parent / 'source-manifest.json').write_text('{}')
        with patch.dict(os.environ, {'XT_CANDIDATE_ROOT': str(work.parent),
                                    'XT_CANDIDATE_SOURCE': str(work),
                                    'XT_PACKAGE_DIR': str(SITE / 'downloads')}):
            with self.assertRaises(ValueError):
                candidate.validate_worker(work)

    def test_check_mode_creates_nothing_and_never_runs_compiler(self):
        output = self.root / 'output'
        argv = ['candidate', '--source', str(self.source), '--entry', 'publish-setup.sh',
                '--output', str(output), '--check']
        with patch.object(sys, 'argv', argv), patch.object(candidate, 'version_check'), \
                patch.object(candidate, 'expected_packages', return_value={'package.exe'}), \
                patch.object(candidate.subprocess, 'run') as run, contextlib.redirect_stdout(io.StringIO()):
            candidate.main()
            run.assert_not_called()
        self.assertFalse(output.exists())

    def test_beta_requires_explicit_version_before_any_output(self):
        argv = ['candidate', '--source', str(self.source), '--entry', 'publish-beta.sh', '--check']
        with patch.object(sys, 'argv', argv), patch.object(candidate, 'version_check'), \
                patch.object(candidate.subprocess, 'run') as run:
            with self.assertRaisesRegex(ValueError, '显式指定'):
                candidate.main()
            run.assert_not_called()

    def test_failed_build_has_no_success_receipt_or_reused_bin(self):
        (self.source / 'bin').mkdir()
        (self.source / 'bin/stale.exe').write_text('old')
        output = self.root / 'output'
        argv = ['candidate', '--source', str(self.source), '--entry', 'publish-setup.sh', '--output', str(output)]
        with patch.object(sys, 'argv', argv), patch.object(candidate, 'version_check'), \
                patch.object(candidate, 'expected_packages', return_value={'package.exe'}), \
                patch.object(candidate.subprocess, 'run', side_effect=subprocess.CalledProcessError(1, ['mock'])):
            with self.assertRaises(subprocess.CalledProcessError):
                candidate.main()
        self.assertFalse((output / 'candidate.json').exists())
        self.assertFalse((output / 'source/bin/stale.exe').exists())
        self.assertEqual((self.source / 'bin/stale.exe').read_text(), 'old')

    def test_partial_product_group_cannot_get_success_receipt(self):
        output = self.root / 'output'
        argv = ['candidate', '--source', str(self.source), '--entry', 'publish-setup.sh', '--output', str(output)]
        def partial(*args, **kwargs):
            (output / 'packages/first.zip').write_bytes(b'fixture')
        with patch.object(sys, 'argv', argv), patch.object(candidate, 'version_check'), \
                patch.object(candidate, 'expected_packages', return_value={'first.zip', 'second.zip'}), \
                patch.object(candidate.subprocess, 'run', side_effect=partial):
            with self.assertRaisesRegex(ValueError, '产物不完整'):
                candidate.main()
        self.assertFalse((output / 'candidate.json').exists())

    def test_corrected_source_versions_pass_readonly_validation(self):
        for product in ('pinming-projects', 'pinming-remote'):
            candidate.version_check(SITE / '远程协助修复工具' / product, product)

    def test_project_portable_entry_rejected_before_any_output(self):
        output = self.root / 'output'
        argv = ['candidate', '--source', str(self.source), '--entry', 'publish-portable.sh',
                '--output', str(output)]
        with patch.object(sys, 'argv', argv), patch.object(candidate, 'version_check') as check, \
                patch.object(candidate.subprocess, 'run') as run:
            with self.assertRaisesRegex(ValueError, '绿色版已取消'):
                candidate.main()
            check.assert_not_called()
            run.assert_not_called()
        self.assertFalse(output.exists())

    def test_project_candidate_groups_are_installers_only(self):
        source = SITE / '远程协助修复工具/pinming-projects'
        for entry, arguments in [('publish-setup.sh', []), ('publish-beta.sh', ['CS1.2.3'])]:
            packages = candidate.expected_packages(source, 'pinming-projects', entry, arguments)
            self.assertEqual(len(packages), 2)
            self.assertTrue(all('-Setup-' in name for name in packages))
        beta = candidate.expected_packages(source, 'pinming-projects', 'publish-beta.sh', ['CS1.2.3'])
        self.assertEqual(beta, {'测试版-XT项目管理-储存端-Setup-CS1.2.3.exe',
                                '测试版-XT项目管理-用户端-Setup-CS1.2.3.exe'})

    def test_printer_candidates_are_installers_only(self):
        source = SITE / '远程协助修复工具/pinming-projects'
        packages = candidate.expected_packages(source, 'pinming-projects', 'publish-print-beta.sh', ['CS1.2.3'])
        self.assertEqual(packages, {'测试版-XT远程打印-Setup-CS1.2.3.exe'})
        stable = candidate.expected_packages(source, 'pinming-projects', 'publish-print.sh', [])
        self.assertEqual(len(stable), 1)
        self.assertTrue(all('-Setup-' in name for name in stable))
        for entry, version in [('publish-print-paid.sh', '1.2.3'), ('publish-print-paid-beta.sh', 'CS1.2.3')]:
            paid = candidate.expected_packages(source, 'pinming-projects', entry, [version])
            self.assertEqual(len(paid), 2)
            self.assertTrue(all('-Setup-' in name and name.endswith('.exe') for name in paid))

    def test_assist_candidates_are_installers_only(self):
        source = SITE / '远程协助修复工具/pinming-remote'
        for entry in ('publish-stable.sh', 'publish-beta.sh'):
            packages = candidate.expected_packages(source, 'pinming-remote', entry, [])
            self.assertEqual(len(packages), 1)
            self.assertTrue(all('-Setup-' in name for name in packages))
        patch_packages = candidate.expected_packages(source, 'pinming-remote', 'publish-mesh-latency-update.sh', [])
        self.assertEqual(len(patch_packages), 1)
        self.assertTrue(all('-延迟更新-' in name and name.endswith('.zip') for name in patch_packages))

    def test_internal_print_entries_rejected_before_any_output(self):
        for entry in ('build-print7.sh', 'build-print-paid.sh'):
            output = self.root / entry
            argv = ['candidate', '--source', str(self.source), '--entry', entry, '--output', str(output)]
            with patch.object(sys, 'argv', argv), patch.object(candidate, 'version_check') as check, \
                    patch.object(candidate.subprocess, 'run') as run:
                with self.assertRaisesRegex(ValueError, '内部程序不再作为独立候选发行'):
                    candidate.main()
                check.assert_not_called()
                run.assert_not_called()
            self.assertFalse(output.exists())

    def test_candidate_installer_calls_supply_numeric_file_version(self):
        for product in ('pinming-projects', 'pinming-remote'):
            root = SITE / '远程协助修复工具' / product
            for path in root.glob('publish*.sh'):
                for line in path.read_text().splitlines():
                    if 'wine "$ISCC"' in line:
                        self.assertIn('/DMyFileVersion=', line, str(path))
            for path in (root / 'installer').glob('*.iss'):
                self.assertIn('VersionInfoVersion={#MyFileVersion}', path.read_text(encoding='utf-8-sig'))

    def pe_fixture(self, version, arch=0x8664):
        data = bytearray(2048)
        data[:2] = b'MZ'
        struct.pack_into('<I', data, 60, 128)
        data[128:132] = b'PE\0\0'
        struct.pack_into('<H', data, 132, arch)
        struct.pack_into('<H', data, 134, 1)
        struct.pack_into('<H', data, 148, 240)
        struct.pack_into('<H', data, 152, 0x20b)
        struct.pack_into('<II', data, 152 + 112 + 16, 0x1000, 1024)
        struct.pack_into('<IIII', data, 152 + 240 + 8, 1024, 0x1000, 1024, 512)
        # RT_VERSION -> name -> language -> IMAGE_RESOURCE_DATA_ENTRY.
        for directory, identifier, target in [(0, 16, 0x80000018), (24, 1, 0x80000030), (48, 1033, 72)]:
            struct.pack_into('<HH', data, 512 + directory + 12, 0, 1)
            struct.pack_into('<II', data, 512 + directory + 16, identifier, target)
        struct.pack_into('<II', data, 512 + 72, 0x1000 + 88, 512)
        blob = 600
        root_key = 'VS_VERSION_INFO\0'.encode('utf-16le')
        data[blob + 6:blob + 6 + len(root_key)] = root_key
        fixed = blob + ((6 + len(root_key) + 3) & ~3)
        parts = list(map(int, version.split('.')))
        parts += [0] * (4 - len(parts))
        struct.pack_into('<IIII', data, fixed, 0xfeef04bd, 0x10000,
                         parts[0] << 16 | parts[1], parts[2] << 16 | parts[3])
        key = 'FileVersion\0'.encode('utf-16le')
        value = (version + '\0').encode('utf-16le')
        start = blob + 102
        value_start = (start + len(key) + 3) & ~3
        struct.pack_into('<HHH', data, start - 6, value_start + len(value) - start + 6, len(value) // 2, 1)
        data[start:start + len(key)] = key
        data[value_start:value_start + len(value)] = value
        return data

    def test_rejects_renamed_old_pe_version(self):
        exe = self.root / 'Product-1.0.72.exe'
        exe.write_bytes(self.pe_fixture('1.0.69'))
        with self.assertRaisesRegex(ValueError, '版本不符'):
            candidate.verify_pe(exe)
        exe.write_bytes(self.pe_fixture('1.0.72.0'))
        candidate.verify_pe(exe)

    def test_setup_arch_can_differ_from_payload(self):
        exe = self.root / 'Product-Setup-CS1.0.3.exe'
        exe.write_bytes(self.pe_fixture('1.0.3.0', 0x14c))
        candidate.verify_pe(exe)

    def test_manifest_resource_version_is_checked(self):
        directory = self.source / 'cmd/example/winres'
        directory.mkdir(parents=True)
        data = {'RT_VERSION': {'#1': {'0000': {
            'fixed': {'file_version': '1.2.3.0', 'product_version': '1.2.3.0'},
            'info': {'0804': {'FileVersion': '1.2.3', 'ProductVersion': '1.2.3'}}}}},
            'RT_MANIFEST': {'#1': {'0409': {'identity': {'version': '1.0.0.0'}}}}}
        (directory / 'winres.json').write_text(json.dumps(data))
        with self.assertRaisesRegex(ValueError, '应用清单'):
            candidate.resource_check(self.source, 'example', '1.2.3')


if __name__ == '__main__':
    unittest.main()
