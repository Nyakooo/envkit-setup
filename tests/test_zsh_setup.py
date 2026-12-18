"""Real zsh startup using an isolated HOME; no login-shell mutations."""
import os
import pty
import select
import shlex
import signal
import time
from pathlib import Path
import subprocess
import tempfile
import unittest

from installer_fixture import FUNCTIONS


class ZshSetupTests(unittest.TestCase):
    def test_finish_enters_interactive_zsh_and_loads_aliases(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            (home / '.zshrc').write_text("alias ter='print -r -- TER_READY'\neval ter\nexit 0\n")
            temp = home / 'installer-tmp'
            temp.mkdir()
            env = dict(os.environ, HOME=tmp, ZDOTDIR=tmp)
            master, slave = pty.openpty()
            try:
                process = subprocess.Popen(
                    ['sh', '-c', FUNCTIONS + '\nTMP="$HOME/installer-tmp"; enter_configured_zsh\n'],
                    env=env, stdin=slave, stdout=slave, stderr=slave)
                os.close(slave)
                slave = None
                process.wait(timeout=10)
                output = b''
                while select.select([master], [], [], 0.2)[0]:
                    try:
                        chunk = os.read(master, 65536)
                    except OSError:
                        break
                    if not chunk:
                        break
                    output += chunk
                self.assertEqual(process.returncode, 0, output.decode(errors='replace'))
                self.assertIn(b'TER_READY', output)
                self.assertFalse(temp.exists())
            finally:
                os.close(master)
                if slave is not None:
                    os.close(slave)
                if 'process' in locals() and process.poll() is None:
                    process.kill()
                    process.wait()

    def test_finish_refreshes_groups_as_same_user_without_sg(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            (home / '.zshrc').write_text("alias ter='print -r -- TER_READY'\neval ter\nexit 0\n")
            temp = home / 'installer-tmp'
            temp.mkdir()
            env = dict(os.environ, HOME=tmp, ZDOTDIR=tmp)
            sudo_stub = home / 'sudo'
            sudo_stub.write_text('#!/bin/sh\n[ "$1" = -u ] && [ "$2" = "$(id -un)" ] && [ "$3" = -- ] || exit 99\nshift 3\nprintf "GROUP_REFRESH_OK\\n"\nexec "$@"\n')
            sudo_stub.chmod(0o755)
            env['PATH'] = tmp + os.pathsep + env['PATH']
            master, slave = pty.openpty()
            try:
                process = subprocess.Popen(
                    ['sh', '-c', FUNCTIONS + '\nDOCKER_GROUP_REFRESH=yes; TMP="$HOME/installer-tmp"; enter_configured_zsh\n'],
                    env=env, stdin=slave, stdout=slave, stderr=slave)
                os.close(slave)
                slave = None
                process.wait(timeout=10)
                output = b''
                while select.select([master], [], [], 0.2)[0]:
                    try:
                        chunk = os.read(master, 65536)
                    except OSError:
                        break
                    if not chunk:
                        break
                    output += chunk
                self.assertEqual(process.returncode, 0, output.decode(errors='replace'))
                self.assertIn(b'TER_READY', output)
                self.assertIn(b'GROUP_REFRESH_OK', output)
                self.assertFalse(temp.exists())
            finally:
                os.close(master)
                if slave is not None:
                    os.close(slave)
                if 'process' in locals() and process.poll() is None:
                    process.kill()
                    process.wait()

    def test_zsh_configure_strips_only_legacy_block_and_skips_missing_or_plain_zshrc(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            env = dict(os.environ, HOME=tmp)
            env.pop('ZDOTDIR', None)
            result = subprocess.run(['sh', '-c', FUNCTIONS + '\nmkdir -p "$STATE"\nzsh_configure'], env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertFalse((home / '.zshrc').exists())

            legacy = (
                '# User header comment\n'
                '# BEGIN ubuntu-init zsh\n'
                'ZSH_THEME=funky\n'
                'alias ra=ranger\n'
                '# END ubuntu-init zsh\n'
                'export MY_SETTING=keep\n'
            )
            (home / '.zshrc').write_text(legacy)
            result = subprocess.run(['sh', '-c', FUNCTIONS + '\nmkdir -p "$STATE"\nzsh_configure\nzsh_configure'], env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            actual = (home / '.zshrc').read_text()
            self.assertIn('# User header comment', actual)
            self.assertIn('export MY_SETTING=keep', actual)
            self.assertNotIn('# BEGIN ubuntu-init zsh', actual)
            self.assertNotIn('funky', actual)
            self.assertNotIn('alias ra', actual)

    def test_existing_user_configuration_is_untouched(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            original = '# User comments\nexport MY_SETTING=keep\n'
            (home / '.zshrc').write_text(original)
            env = dict(os.environ, HOME=tmp)
            env.pop('ZDOTDIR', None)
            result = subprocess.run(['sh', '-c', FUNCTIONS + '\nzsh_configure'], env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertEqual((home / '.zshrc').read_text(), original)

    def test_omz_migration_preserves_user_config_and_comments(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            autosug = home / 'autosug.zsh'
            syntax = home / 'syntax.zsh'
            autosug.write_text('# autosug\n')
            syntax.write_text('# syntax\n')
            (home / '.git.plugin.zsh').write_text("alias gst='git status'\n")
            starship = home / '.local/bin/starship'
            starship.parent.mkdir(parents=True)
            starship.write_text('#!/bin/sh\necho "export STARSHIP_OK=1"\n')
            starship.chmod(0o755)
            omz_zshrc = (
                '# User top comment\n'
                'export ZSH="$HOME/.oh-my-zsh"\n'
                'ZSH_THEME="funky"\n'
                'plugins=(\n  git\n  zsh-autosuggestions\n)\n'
                'source $ZSH/oh-my-zsh.sh\n'
                '\n'
                '# Custom nvm and local bin\n'
                'export NVM_DIR="$HOME/.nvm"\n'
                'export PATH="$HOME/.local/bin:$PATH"\n'
                "alias ll='ls -la'\n"
            )
            (home / '.zshrc').write_text(omz_zshrc)
            env = dict(
                os.environ,
                HOME=tmp,
                ZSH_AUTOSUGGESTIONS_SCRIPT=str(autosug),
                ZSH_SYNTAX_HIGHLIGHTING_SCRIPT=str(syntax),
            )
            env.pop('ZDOTDIR', None)
            result = subprocess.run(['sh', '-c', FUNCTIONS + '\nmkdir -p "$STATE"\nzsh_customize\nzsh_customize'], env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            actual = (home / '.zshrc').read_text()
            self.assertIn('# User top comment', actual)
            self.assertIn('# Custom nvm and local bin', actual)
            self.assertIn('export NVM_DIR="$HOME/.nvm"', actual)
            self.assertIn('export PATH="$HOME/.local/bin:$PATH"', actual)
            self.assertIn("alias ll='ls -la'", actual)
            self.assertNotIn('oh-my-zsh', actual)
            self.assertNotIn('ZSH_THEME', actual)
            self.assertNotIn('plugins=(', actual)
            self.assertIn('autoload -Uz compinit && compinit', actual)
            self.assertIn('git_current_branch() { git symbolic-ref --short HEAD 2>/dev/null }', actual)
            self.assertIn('/usr/share/zsh-autosuggestions/zsh-autosuggestions.zsh', actual)
            self.assertIn('/usr/share/zsh-syntax-highlighting/zsh-syntax-highlighting.zsh', actual)
            self.assertEqual(actual.count('# BEGIN ubuntu-init shell extras'), 1)
            self.assertEqual(actual.count('# BEGIN ubuntu-init shell aliases'), 1)

    def test_network_failure_never_changes_shell_or_creates_custom_config(self):
        with tempfile.TemporaryDirectory() as tmp:
            env = dict(os.environ, HOME=tmp)
            env.pop('ZDOTDIR', None)
            code = FUNCTIONS + '''
TMP="$HOME/tmp"; mkdir -p "$TMP" "$STATE"
apt() { return 0; }
starship_install() { return 0; }
download() { return 1; }
chsh() { echo unexpected-chsh; return 99; }
if zsh_setup; then exit 98; fi
[ ! -f "$HOME/.zshrc" ]
[ ! -f "$HOME/.git.plugin.zsh" ]
'''
            result = subprocess.run(['sh', '-c', code], env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertNotIn('unexpected-chsh', result.stdout)

    def test_minimal_zsh_setup_installs_starship_git_plugin_and_validates_startup(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            autosug = home / 'autosug.zsh'
            syntax = home / 'syntax.zsh'
            autosug.write_text('# autosug\n')
            syntax.write_text('# syntax\n')
            env = dict(
                os.environ,
                HOME=tmp,
                ZSH_AUTOSUGGESTIONS_SCRIPT=str(autosug),
                ZSH_SYNTAX_HIGHLIGHTING_SCRIPT=str(syntax),
            )
            env.pop('ZDOTDIR', None)
            code = FUNCTIONS + r'''
TMP="$HOME/tmp"; mkdir -p "$TMP" "$STATE"
apt() {
  [ "$1" = install ] && [ "$4" = zsh-autosuggestions ] && [ "$5" = zsh-syntax-highlighting ]
}
starship_install() {
  mkdir -p "$HOME/.local/bin"
  cat > "$HOME/.local/bin/starship" <<'STARSHIP'
#!/bin/sh
if [ "$1" = init ] && [ "$2" = zsh ]; then
  printf 'export STARSHIP_INIT_OK=1\n'
else
  printf 'starship 1.22.1\n'
fi
STARSHIP
  chmod +x "$HOME/.local/bin/starship"
}
download() {
  [ "$1" = https://raw.githubusercontent.com/ohmyzsh/ohmyzsh/master/plugins/git/git.plugin.zsh ] || return 1
  printf "alias gst='git status'\n" > "$2"
}
getent() { printf 'test:x:1000:1000::%s:%s\n' "$HOME" "$(command -v zsh)"; }
refresh_zsh_env() { :; }
zsh_setup
zsh_customize
TERM=xterm-256color zsh -f -c 'source "$HOME/.zshrc"; [[ "$HISTFILE" = "$HOME/.zsh_history" && "$HISTSIZE" -ge 10000 && "$SAVEHIST" -ge 10000 && -o share_history && -o auto_cd && "$(bindkey "^[[A")" == *up-line-or-beginning-search && "$(bindkey "^[[B")" == *down-line-or-beginning-search && "$(bindkey "^[[3~")" == *delete-char && "$(bindkey "^[[1;5C")" == *forward-word && "${aliases[ll]}" = "ls -alF" && "${aliases[ls]}" = "ls --color=auto" && "$STARSHIP_INIT_OK" = 1 && "${aliases[ra]}" = ranger && "${aliases[tick]}" = "$HOME/.local/bin/ticktop" && "${aliases[gst]}" = "git status" ]] && typeset -f git_current_branch >/dev/null'
TERM=dumb zsh -f -c 'source "$HOME/.zshrc"; [[ -z "${STARSHIP_INIT_OK:-}" ]]'
mkdir -p "$HOME/.local/bin"
printf '#!/bin/sh\necho before-update\n' > "$HOME/.local/bin/termihomo"
chmod +x "$HOME/.local/bin/termihomo"
zsh -f -c 'source "$HOME/.zshrc"; eval ter' | grep -qx before-update
printf '#!/bin/sh\necho after-update\n' > "$HOME/.local/bin/termihomo"
zsh -f -c 'source "$HOME/.zshrc"; eval ter' | grep -qx after-update
[ "$(grep -c '^# BEGIN ubuntu-init shell extras' "$HOME/.zshrc")" -eq 1 ]
[ "$(grep -c '^# BEGIN ubuntu-init shell aliases' "$HOME/.zshrc")" -eq 1 ]
'''
            result = subprocess.run(['sh', '-c', code], env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_starship_configure_writes_funky_config_and_preserves_custom(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            env = dict(os.environ, HOME=tmp)
            env.pop('XDG_CONFIG_HOME', None)
            env.pop('ZDOTDIR', None)
            code = FUNCTIONS + '''
TMP="$HOME/tmp"; mkdir -p "$TMP" "$STATE"
starship_configure
starship_configure
'''
            result = subprocess.run(['sh', '-c', code], env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            cfg = home / '.config/starship.toml'
            self.assertTrue(cfg.is_file())
            content = cfg.read_text()
            self.assertIn('# Managed by EnvKit (funky theme)', content)
            self.assertIn('╭─$directory─$username$hostname$status$git_branch$git_status', content)
            self.assertIn('╰─$character', content)

            custom = '# Custom starship config\nadd_newline = true\n'
            cfg.write_text(custom)
            result = subprocess.run(['sh', '-c', code], input='n\n', env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertIn('是否覆盖为 EnvKit 的 funky 主题？ [y/N]', result.stdout)
            self.assertEqual(cfg.read_text(), custom)

            result = subprocess.run(['sh', '-c', code], input='y\n', env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertIn('# Managed by EnvKit (funky theme)', cfg.read_text())
            bak = home / '.config/starship.toml.bak'
            self.assertEqual(bak.read_text(), custom)

            custom2 = '# Second custom starship config\nadd_newline = false\n'
            cfg.write_text(custom2)
            result = subprocess.run(['sh', '-c', code], input='y\n', env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertEqual(bak.read_text(), custom2)
            self.assertIn('# Managed by EnvKit (funky theme)', cfg.read_text())

    def test_missing_component_never_writes_customization(self):
        for missing in ['autosuggestions', 'syntax', 'git_plugin', 'starship']:
            with self.subTest(missing=missing), tempfile.TemporaryDirectory() as tmp:
                home = Path(tmp)
                autosug = home / 'autosug.zsh'
                syntax = home / 'syntax.zsh'
                if missing != 'autosuggestions':
                    autosug.write_text('# autosug\n')
                if missing != 'syntax':
                    syntax.write_text('# syntax\n')
                if missing != 'git_plugin':
                    (home / '.git.plugin.zsh').write_text("alias gst='git status'\n")
                if missing != 'starship':
                    starship = home / '.local/bin/starship'
                    starship.parent.mkdir(parents=True)
                    starship.write_text('#!/bin/sh\necho "starship 1.0.0"\n')
                    starship.chmod(0o755)
                original = '# Original comments\nexport KEEP_ME=1\n'
                (home / '.zshrc').write_text(original)
                env = dict(
                    os.environ,
                    HOME=tmp,
                    PATH='/usr/bin:/bin',
                    ZSH_AUTOSUGGESTIONS_SCRIPT=str(autosug),
                    ZSH_SYNTAX_HIGHLIGHTING_SCRIPT=str(syntax),
                )
                env.pop('ZDOTDIR', None)
                result = subprocess.run(['sh', '-c', FUNCTIONS + '\nif zsh_customize; then exit 99; fi'], env=env, capture_output=True, text=True)
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertEqual((home / '.zshrc').read_text(), original)

    def test_source_custom_zshrc_updates_parent_installer_environment(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            zdot = root / 'zsh config'
            zdot.mkdir()
            (zdot / '.zshrc').write_text('export PATH="$HOME/node bin:$PATH"\nexport NVM_DIR="$HOME/nvm path"\n')
            old_proxy = '# BEGIN ubuntu-init proxy\nexport http_proxy=http://127.0.0.1:9999\n# END ubuntu-init proxy\n'
            with (zdot / '.zshrc').open('a') as stream:
                stream.write(old_proxy)
            (root / '.profile').write_text('export KEEP_ME=yes\n' + old_proxy)
            env = dict(os.environ, HOME=tmp, ZDOTDIR=str(zdot))
            code = FUNCTIONS + '''
TMP="$1"; trap - EXIT
STATE="$HOME/state"; mkdir -p "$STATE"
export http_proxy=http://127.0.0.1:18080
zsh_configure
cleanup_legacy_proxy_env
[ "$NVM_DIR" = "$HOME/nvm path" ]
[ "$http_proxy" = http://127.0.0.1:18080 ]
case "$PATH" in "$HOME/node bin:"*) ;; *) exit 97 ;; esac
[ ! -e "$HOME/.zshrc" ]
'''
            result = subprocess.run(['sh', '-c', code, 'test', tmp], env=env, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertNotIn('ubuntu-init proxy', (zdot / '.zshrc').read_text())
            self.assertNotIn('ubuntu-init proxy', (root / '.profile').read_text())
            self.assertIn('KEEP_ME=yes', (root / '.profile').read_text())

    def test_nested_zsh_does_not_suspend_foreground_installer(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / '.zshrc').write_text('export CUSTOM_VAR=ok\nexport ZSH_CACHE_DIR="$HOME/cache"\n')
            script = root / 'installer.sh'
            script.write_text(FUNCTIONS + '''
TMP="$HOME/tmp"; mkdir -p "$TMP"
refresh_zsh_env
validate_zsh_startup
printf 'KEYBOARD_NEXT\\nTRAE_NEXT\\n'
''')
            pid, fd = pty.fork()
            if pid == 0:
                os.environ['HOME'] = tmp
                os.environ.pop('ZDOTDIR', None)
                os.execvp('zsh', ['zsh', '-f'])
            output = b''
            try:
                command = 'sh ' + shlex.quote(str(script)) + '; printf "__INSTALLER_EXIT=%s\\n" $?\n'
                os.write(fd, command.encode())
                deadline = time.monotonic() + 10
                while time.monotonic() < deadline:
                    if not select.select([fd], [], [], 0.2)[0]:
                        continue
                    try:
                        block = os.read(fd, 65536)
                    except OSError:
                        break
                    if not block:
                        break
                    output += block
                    if b'__INSTALLER_EXIT=0\r\n' in output or b'suspended (tty input)' in output:
                        break
            finally:
                try:
                    os.kill(pid, signal.SIGHUP)
                except ProcessLookupError:
                    pass
                os.close(fd)
                os.waitpid(pid, 0)
            text = output.decode(errors='replace')
            self.assertNotIn('suspended (tty input)', text)
            self.assertIn('__INSTALLER_EXIT=0', text)
            self.assertIn('KEYBOARD_NEXT', text)
            self.assertIn('TRAE_NEXT', text)


if __name__ == '__main__':
    unittest.main()
