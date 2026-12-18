"""Repeat real configuration paths with isolated files and service stubs."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / 'install-ubuntu.sh'
FUNCTIONS = SCRIPT.read_text().split('\n# Single execution entry point.', 1)[0]


class RerunTests(unittest.TestCase):
    def shell(self, home, code):
        env = dict(os.environ, HOME=str(home), PATH=str(home / 'bin') + ':' + os.environ['PATH'])
        env.pop('ZDOTDIR', None)
        result = subprocess.run(['sh'], input=FUNCTIONS + '''
trap - EXIT
TMP="$HOME/tmp"; mkdir -p "$TMP" "$STATE"
STEP_EVENTS="$TMP/events"; export STEP_EVENTS
refresh_zsh_env() { :; }
''' + code, env=env, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        return result

    def test_vim_zsh_and_proxy_files_unchanged_then_missing_config_repaired(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            autosug = home / 'autosug.zsh'
            syntax = home / 'syntax.zsh'
            autosug.write_text('# autosug\n')
            syntax.write_text('# syntax\n')
            (home / '.git.plugin.zsh').write_text("alias gst='git status'\n")
            starship = home / '.local/bin/starship'
            starship.parent.mkdir(parents=True)
            starship.write_text('#!/bin/sh\necho "starship 1.0.0"\n')
            starship.chmod(0o755)
            (home / '.zshrc').write_text('export MY_SETTING=keep\n')
            (home / '.profile').write_text('export KEEP_ME=yes\n')
            command = (
                f'ZSH_AUTOSUGGESTIONS_SCRIPT="{autosug}" '
                f'ZSH_SYNTAX_HIGHLIGHTING_SCRIPT="{syntax}" '
                'zsh_customize\n'
                'vim_setup\ncleanup_legacy_proxy_env\n'
            )
            self.shell(home, command)
            files = [home / name for name in ['.vimrc', '.zshrc', '.profile']]
            before = [(p.read_bytes(), p.stat().st_mtime_ns, p.stat().st_ino) for p in files]
            self.shell(home, command)
            self.assertEqual(before, [(p.read_bytes(), p.stat().st_mtime_ns, p.stat().st_ino) for p in files])
            (home / '.vimrc').unlink()
            self.shell(home, 'vim_setup\n')
            self.assertEqual((home / '.vimrc').read_bytes(), before[0][0])

if __name__ == '__main__':
    unittest.main()
