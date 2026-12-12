"""Exercise release lookups through the installer's real download function."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import unittest

from installer_fixture import FUNCTIONS


class ManifestTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.cache = self.root / '.cache/envkit'
        self.cache.mkdir(parents=True)
        self.calls = self.root / 'calls'
        self.now = int(time.time())
        self.release = dict(tag_name='v1.2.3', assets=[])
        self.manifest = dict(schema=1, packages={repo: dict(checked_at=self.now, release=self.release)
                                               for repo in ('nvm-sh/nvm', 'zed-industries/zed')})
        curl = self.root / 'curl'
        curl.write_text("""#!/bin/sh
set -eu
while [ "$#" -gt 0 ]; do
 case "$1" in
  --dump-header) shift; header=$1 ;;
  --output) shift; out=$1 ;;
  https://*) url=$1 ;;
 esac
 shift
done
echo "$url" >> "$HOME/calls"
: > "$header"
case "$url" in
 *manifest.json) cp "$HOME/manifest" "$out"; printf 200 ;;
 *) printf '%s' "$HEADERS" > "$header"; printf '%s' "$BODY" > "$out"; printf '%s' "$STATUS" ;;
esac
""")
        curl.chmod(0o755)

    def lookup(self, *repos, status=200, headers='', body=None):
        (self.root / 'manifest').write_text(json.dumps(self.manifest))
        env = dict(os.environ, HOME=str(self.root), PATH=str(self.root)+':'+os.environ['PATH'],
                   STATUS=str(status), HEADERS=headers, BODY=json.dumps(body or self.release))
        code = FUNCTIONS + '''
TMP=$(mktemp -d "$HOME/run.XXXXXX")
for repo do
  download "https://api.github.com/repos/$repo/releases/latest" "$HOME/result" || exit 1
done
'''
        return subprocess.run(['sh', '-c', code, 'test', *repos], env=env, capture_output=True, text=True)

    def test_shared_cache_and_multiple_repos(self):
        for _ in range(2):
            res = self.lookup('nvm-sh/nvm', 'zed-industries/zed')
            self.assertEqual(res.returncode, 0, res.stderr)
        self.assertEqual(len(self.calls.read_text().splitlines()), 1)
        self.assertEqual(json.loads((self.root / 'result').read_text()), self.release)

    def test_old_entry_falls_back_and_throttles_only_api(self):
        self.manifest['packages']['nvm-sh/nvm']['checked_at'] -= 12000
        res = self.lookup('nvm-sh/nvm', status=403, headers=f'X-RateLimit-Remaining: 0\r\nX-RateLimit-Reset: {self.now+600}\r\n')
        self.assertNotEqual(res.returncode, 0)
        self.assertIn('限流', res.stderr)
        self.assertNotEqual(self.lookup('nvm-sh/nvm').returncode, 0)
        self.assertEqual(self.lookup('zed-industries/zed').returncode, 0)
        self.assertEqual(len(self.calls.read_text().splitlines()), 2)

    def test_permission_error_does_not_block_other_repos(self):
        self.manifest = {}
        res = self.lookup('nvm-sh/nvm', status=403)
        self.assertNotEqual(res.returncode, 0)
        self.assertNotIn('限流', res.stderr)
        self.assertEqual(self.lookup('zed-industries/zed').returncode, 0)
        self.assertFalse((self.cache / 'manifest.json').exists())

    def test_secondary_limit_with_retry_after(self):
        res = self.lookup('other/repo', status=429, headers='retry-after: 120\n')
        self.assertNotEqual(res.returncode, 0)
        self.assertGreaterEqual(int((self.cache / 'github-retry-at').read_text()), self.now+120)

    def test_incomplete_manifest_recovers_without_waiting_for_cache_expiry(self):
        repo = 'Nyakooo/termune'
        self.manifest['packages'][repo] = dict(checked_at=self.now, release=self.release)
        self.assertNotEqual(self.lookup(repo, status=404).returncode, 0)
        self.assertFalse((self.cache / 'manifest.json').exists())
        name = 'termune-x86_64-unknown-linux-gnu'
        asset = dict(name=name, digest='sha256:' + 'a' * 64,
                     browser_download_url=f'https://github.com/{repo}/releases/download/v1.2.3/{name}')
        self.manifest['packages'][repo]['release'] = dict(self.release, assets=[asset])
        self.assertEqual(self.lookup(repo, status=404).returncode, 0)
        self.assertEqual(json.loads((self.root / 'result').read_text())['assets'], [asset])

    def test_success_consuming_last_request_stops_next_fallback(self):
        headers = f'x-ratelimit-remaining: 0\nx-ratelimit-reset: {self.now+300}\n'
        self.assertEqual(self.lookup('test/a', headers=headers).returncode, 0)
        self.assertNotEqual(self.lookup('test/b').returncode, 0)
        self.assertEqual(len(self.calls.read_text().splitlines()), 2)

    def test_official_deb_uses_manifest_digest(self):
        for repo, name, command in [
            ('concord-net/FlClash', 'FlClash-1.2.3-linux-amd64.deb', 'flclash'),
            ('localsend/localsend', 'LocalSend-1.2.3-linux-x86-64.deb', 'localsend')
        ]:
            url = f'https://github.com/{repo}/releases/download/v1.2.3/{name}'
            asset = dict(name=name, digest='sha256:' + 'a' * 64, browser_download_url=url)
            self.manifest['packages'][repo] = dict(checked_at=self.now, release=dict(self.release, assets=[asset]))
            (self.cache / 'manifest.json').write_text(json.dumps(self.manifest))
            code = FUNCTIONS + '''
TMP=$(mktemp -d "$HOME/run.XXXXXX")
ARCH=amd64
remote_deb_install() { echo "$3 $5"; }
flclash_autostart() { :; }
''' + command
            result = subprocess.run(['sh', '-c', code], env=dict(os.environ, HOME=str(self.root),
                                    PATH=str(self.root)+':'+os.environ['PATH']), capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn(url + ' ' + 'a' * 64, result.stdout)
            self.assertFalse(self.calls.exists())
