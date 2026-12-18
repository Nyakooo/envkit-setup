"""Publish only the GitHub release fields and Linux assets EnvKit consumes."""
import json
import os
from http.client import HTTPException
from pathlib import Path
import re
import sys
import time
from urllib.error import HTTPError
from urllib.request import Request, urlopen


# One required asset per supported platform. Zed and nvm use only the tag.
PACKAGES = {
    "Nyakooo/envkit-setup": ["envkit-linux-{arch}"],
    "Nyakooo/termihomo": [r"termihomo-linux-{arch}\.tar\.gz"],
    "Nyakooo/ticktop": [r"ticktop-{cpu}-unknown-linux-musl\.tar\.gz"],
    "Nyakooo/termune": ["termune-{cpu}-unknown-linux-gnu"],
    "starship/starship": [r"starship-{cpu}-unknown-linux-musl\.tar\.gz"],
    "guohuiyuan/go-music-dl": [r"go-music-dl_linux_{arch}\.tar\.gz"],
    "Nyakooo/ai-quota": [r"ai-quota_[^/]+_{arch}\.deb"],
    "Nyakooo/sysbar": [r"sysbar_{version}_{arch}\.deb"],
    "t8y2/dbx": [r"DBX_{version}_{arch}\.deb"],
    "Gloridust/WowType": [r"wowtype_[^/]+_ubuntu24\.04_{arch}\.deb",
                         r"wowtype_[^/]+_ubuntu26\.04_{arch}\.deb"],
    "localsend/localsend": [r".*linux-{localsend}\.deb"],
    "concord-net/FlClash": [r".*linux-amd64\.deb"],
    "nvm-sh/nvm": [],
    "zed-industries/zed": [],
}


def validate(repo, data):
    tag = data["tag_name"]
    if data["draft"] is not False or data["prerelease"] is not False or not re.fullmatch(
            r"v[0-9]+\.[0-9]+\.[0-9]+", tag):
        raise ValueError("invalid stable tag")
    selected = []
    for arch, cpu, localsend in [("amd64", "x86_64", "x86-64"), ("arm64", "aarch64", "(aarch64|arm-?64)")]:
        if repo == "concord-net/FlClash" and arch != "amd64":
            continue
        for pattern in PACKAGES[repo]:
            regex = re.compile(pattern.format(arch=arch, cpu=cpu, localsend=localsend, version=re.escape(tag[1:])))
            asset = next((a for a in data["assets"] if regex.fullmatch(a["name"])), None)
            if not asset:
                raise ValueError(f"missing {arch} asset")
            name = asset["name"]
            url = f"https://github.com/{repo}/releases/download/{tag}/{name}"
            if (not re.fullmatch(r"[A-Za-z0-9._+-]+", name) or asset["browser_download_url"] != url
                    or not re.fullmatch(r"sha256:[a-f0-9]{64}", asset["digest"])):
                raise ValueError(f"invalid {arch} asset URL or checksum")
            selected.append({"name": name, "browser_download_url": url, "digest": asset["digest"]})
    return {"tag_name": tag, "draft": False, "prerelease": False, "assets": selected}


def fetch(repo):
    request = Request(f"https://api.github.com/repos/{repo}/releases/latest",
                      headers={"Authorization": "Bearer " + os.environ["GITHUB_TOKEN"]})
    with urlopen(request, timeout=15) as response:
        return json.load(response)


def generate(previous, now):
    packages = {}
    limited = False
    for repo in PACKAGES:
        old = previous.get(repo)
        if old:
            packages[repo] = old
        if limited:
            continue
        try:
            release = validate(repo, fetch(repo))
        except (OSError, HTTPException, ValueError, KeyError, TypeError) as error:
            print(f"::warning::{repo}: {error}", file=sys.stderr)
            if isinstance(error, HTTPError):
                limited = error.code == 429 or (error.code == 403 and (
                    error.headers.get("Retry-After") or error.headers.get("X-RateLimit-Remaining") == "0"
                    or b"rate limit" in error.read(4096).lower()))
                error.close()
            continue
        # Keep unchanged checks fresh within the clients' three-hour lifetime.
        if old and old["release"] == release and 0 <= now - old["checked_at"] < 90 * 60:
            continue
        packages[repo] = {"checked_at": now, "release": release}
    if not packages:
        raise ValueError("no valid GitHub releases")
    return {"schema": 1, "packages": packages}


if __name__ == "__main__":
    path = Path(sys.argv[1])
    previous = json.loads(path.read_text())["packages"] if path.exists() else {}
    manifest = generate(previous, int(time.time()))
    path.write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n")
