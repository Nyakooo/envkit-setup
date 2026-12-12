import unittest
from unittest.mock import patch
from urllib.error import HTTPError

from scripts import manifest


REPO = "Nyakooo/envkit-setup"


def release(version="1.2.3"):
    tag = "v" + version
    files = ["envkit-linux-amd64", "envkit-linux-arm64", "SHA256SUMS"]
    return {
        "tag_name": tag, "prerelease": False, "draft": False,
        "assets": [{"name": name, "digest": "sha256:" + "a" * 64,
                    "browser_download_url": f"https://github.com/{REPO}/releases/download/{tag}/{name}"}
                   for name in files],
    }


class ManifestTests(unittest.TestCase):
    def setUp(self):
        packages = patch.dict(manifest.PACKAGES, {REPO: manifest.PACKAGES[REPO]}, clear=True)
        packages.start()
        self.addCleanup(packages.stop)
        fetch = patch.object(manifest, "fetch", return_value=release())
        self.fetch = fetch.start()
        self.addCleanup(fetch.stop)

    def test_incomplete_release_does_not_advance_version_or_timestamp(self):
        previous = manifest.generate({}, 100)["packages"]
        new = release("1.2.4")
        self.fetch.return_value = dict(new, assets=new["assets"][:1])
        retained = manifest.generate(previous, 10000)["packages"]
        self.assertEqual(retained[REPO]["checked_at"], 100)
        self.assertEqual(retained[REPO]["release"]["tag_name"], "v1.2.3")
        self.fetch.return_value = new
        updated = manifest.generate(retained, 10001)["packages"][REPO]
        self.assertEqual(updated["checked_at"], 10001)
        self.assertEqual(updated["release"]["tag_name"], "v1.2.4")
        self.assertEqual(len(updated["release"]["assets"]), 2)

    def test_rejects_malformed_checksum_and_cross_repository_urls(self):
        for field, value in [("digest", None), ("digest", "sha256:bad"),
                             ("browser_download_url", "https://github.com/example/other/releases/download/v1/app")]:
            with self.subTest(field=field, value=value):
                data = release()
                data["assets"][0][field] = value
                with self.assertRaises((ValueError, TypeError)):
                    manifest.validate(REPO, data)

    def test_rate_limit_stops_remaining_requests_and_retains_entries(self):
        manifest.PACKAGES["nvm-sh/nvm"] = []
        self.fetch.side_effect = [release(), dict(release(), assets=[])]
        previous = manifest.generate({}, 100)["packages"]
        self.fetch.reset_mock()
        self.fetch.side_effect = HTTPError("", 429, "limited", {}, None)
        self.assertEqual(manifest.generate(previous, 10000)["packages"], previous)
        self.fetch.assert_called_once_with(REPO)

    def test_unchanged_release_skips_rewrite_but_renews_before_expiry(self):
        previous = manifest.generate({}, 100)["packages"]
        self.assertEqual(manifest.generate(previous, 3700)["packages"][REPO]["checked_at"], 100)
        self.assertEqual(manifest.generate(previous, 7300)["packages"][REPO]["checked_at"], 7300)
