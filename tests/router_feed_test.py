"""Verify feed index, package hash and usign envelopes using independent OpenSSL."""
import base64
import gzip
import hashlib
import pathlib
import os
import subprocess
import tempfile
import unittest

ROOT=pathlib.Path(__file__).resolve().parents[1]
FEED=pathlib.Path(os.environ.get('KJROUTER_TEST_FEED', str(ROOT/'downloads/router')))

class FeedTests(unittest.TestCase):
    def test_index_and_package(self):
        raw=(FEED/'Packages').read_bytes()
        self.assertEqual(gzip.decompress((FEED/'Packages.gz').read_bytes()),raw)
        entries=[dict(line.split(': ',1) for line in part.splitlines() if ': ' in line) for part in raw.decode().strip().split('\n\n')]
        self.assertTrue(entries)
        for entry in entries:
            self.assertEqual(entry['Package'],'luci-app-kjrouter')
            self.assertEqual(entry['Architecture'],'all')
            self.assertEqual(pathlib.Path(entry['Filename']).name,entry['Filename'])
            package=(FEED/entry['Filename']).read_bytes()
            self.assertEqual(hashlib.sha256(package).hexdigest(),entry['SHA256sum'])
            self.assertEqual(len(package),int(entry['Size']))
        self.assertEqual((FEED/'kjrouter-feed.conf').read_text(),'src/gz kjrouter_stable https://zero.kj1001.top/downloads/router\n')
    def test_usign_envelope_and_signature(self):
        public=base64.b64decode((FEED/'kjrouter-feed.pub').read_text().splitlines()[1],validate=True)
        signature=base64.b64decode((FEED/'Packages.sig').read_text().splitlines()[1],validate=True)
        self.assertEqual(len(public),42)
        self.assertEqual(len(signature),74)
        self.assertEqual(public[:10],signature[:10])
        self.assertEqual(public[:2],b'Ed')
        with tempfile.TemporaryDirectory() as temp:
            temp=pathlib.Path(temp)
            # RFC8410 SubjectPublicKeyInfo for an Ed25519 raw public key.
            (temp/'public.der').write_bytes(bytes.fromhex('302a300506032b6570032100')+public[10:])
            (temp/'signature').write_bytes(signature[10:])
            cmd=['openssl','pkeyutl','-verify','-pubin','-keyform','DER','-inkey',str(temp/'public.der'),'-rawin','-sigfile',str(temp/'signature'),'-in',str(FEED/'Packages')]
            subprocess.run(cmd,check=True,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
            (temp/'bad').write_bytes((FEED/'Packages').read_bytes()+b'tamper')
            cmd[-1]=str(temp/'bad')
            self.assertNotEqual(subprocess.run(cmd,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL).returncode,0)
    def test_secret_is_not_published(self):
        for path in FEED.iterdir():
            self.assertFalse(path.name.endswith(('.php','.pem')))
            if path.is_file() and path.suffix!='.ipk':
                self.assertNotIn(b'PRIVATE KEY',path.read_bytes())

if __name__=='__main__':unittest.main()
