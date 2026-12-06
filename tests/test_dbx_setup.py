"""Validate DBX release selection without installing a host package."""
import json
from pathlib import Path
import subprocess
import tempfile
import unittest

SOURCE = (Path(__file__).resolve().parents[1] / 'install-ubuntu.sh').read_text()
CODE = SOURCE.split("<<'PYDBX'\n", 1)[1].split('\nPYDBX', 1)[0]


class DBXSetupTests(unittest.TestCase):
    def select(self, arch, assets, **extra):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / 'release.json'
            path.write_text(json.dumps({'tag_name': 'v0.6.77', 'assets': assets, **extra}))
            return subprocess.run(['python3', '-c', CODE, str(path), arch], capture_output=True, text=True)

    def test_selects_formal_architecture_and_requires_digest(self):
        for arch in ('amd64', 'arm64'):
            name = f'DBX_0.6.77_{arch}.deb'
            url = f'https://github.com/t8y2/dbx/releases/download/v0.6.77/{name}'
            asset = {'name': name, 'browser_download_url': url, 'digest': 'sha256:' + 'a' * 64}
            with self.subTest(arch=arch):
                result = self.select(arch, [asset])
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(result.stdout.splitlines(), [url, 'a' * 64])
                self.assertNotEqual(self.select(arch, [{**asset, 'digest': ''}]).returncode, 0)
                self.assertNotEqual(self.select(arch, [asset], prerelease=True).returncode, 0)
                self.assertNotEqual(self.select(arch, [{**asset, 'name': name.replace('_0.6.77_', '_0.6.77-beta_')}]).returncode, 0)


if __name__ == '__main__':
    unittest.main()
