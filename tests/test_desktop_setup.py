"""Run embedded installers in a temporary HOME; never install packages or change the desktop."""
import configparser
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / 'install-ubuntu.sh'
TEXT = SCRIPT.read_text()


def payload(marker):
    start = TEXT.index(marker)
    return TEXT[start:TEXT.index('\nPY\n', start)]


class DesktopSetupTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix='desktop-test-')
        self.addCleanup(self.temp.cleanup)
        self.home = Path(self.temp.name) / 'home with spaces'
        self.home.mkdir()
        self.env = dict(os.environ, HOME=str(self.home))

    def python(self, code, *args):
        result = subprocess.run(['/usr/bin/python3', '-c', code, *map(str, args)],
                                env=self.env, text=True, capture_output=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        return result

    def test_flameshot_shortcuts_preserve_unrelated_bindings_and_backup(self):
        code = payload('# ubuntu-init Flameshot shortcuts:')
        check = r'''
from gi.repository import Gio
from pathlib import Path
import json, subprocess
shell = Gio.Settings.new('org.gnome.shell.keybindings')
shell.set_strv('show-screenshot-ui', ['Print', '<Alt><Control>a', '<Super>Print'])
shell.set_strv('screenshot-window', ['<Alt>Print'])
media = Gio.Settings.new('org.gnome.settings-daemon.plugins.media-keys')
base = '/org/gnome/settings-daemon/plugins/media-keys/custom-keybindings/'
paths = [base + 'terminal/', base + 'old-screenshot/']
media.set_strv('custom-keybindings', paths)
for path, binding in zip(paths, ['<Control><Alt>t', '<Primary><Alt>a']):
    st = Gio.Settings.new_with_path('org.gnome.settings-daemon.plugins.media-keys.custom-keybinding', path)
    st.set_string('binding', binding)
    st.set_string('command', 'original-command')
INSTALLER
backup = Path(__import__('sys').argv[1]) / 'desktop-backup/screenshot-shortcuts.json'
original = backup.read_text()
wrapper_before = (wrapper.read_bytes(), wrapper.stat().st_mtime_ns)
INSTALLER
assert not changed
assert (wrapper.read_bytes(), wrapper.stat().st_mtime_ns) == wrapper_before
assert backup.read_text() == original
assert shell.get_strv('show-screenshot-ui') == ['<Super>Print']
assert shell.get_strv('screenshot-window') == ['<Alt>Print']
registered = media.get_strv('custom-keybindings')
assert len(registered) == len(set(registered)) == 4
for suffix, binding in [('flameshot/', '<Control><Alt>a'), ('flameshot-print/', 'Print'),
                        ('terminal/', '<Control><Alt>t'), ('old-screenshot/', '')]:
    st = Gio.Settings.new_with_path('org.gnome.settings-daemon.plugins.media-keys.custom-keybinding', base + suffix)
    assert st.get_string('binding') == binding
    if suffix.startswith('flameshot'):
        assert 'flameshot-screenshot' in st.get_string('command')
assert json.loads(original)['shell']['show-screenshot-ui'] == ['Print', '<Alt><Control>a', '<Super>Print']
wrapper = Path.home() / '.local/bin/flameshot-screenshot'
subprocess.run(['sh', '-n', str(wrapper)], check=True)
assert 'QT_QPA_PLATFORM=wayland' in wrapper.read_text()
assert not (Path.home() / '.config/autostart').exists()
'''
        check = check.replace('INSTALLER', 'exec(' + repr(code) + ')')
        self.env['GSETTINGS_BACKEND'] = 'memory'
        self.python(check, self.home / 'state')

    def test_wowtype_is_the_only_chinese_input_method_and_enabled_by_default(self):
        root = self.home / '.config/fcitx5'
        root.mkdir(parents=True)
        config = root / 'config'
        config.write_text('[Behavior]\nActiveByDefault=False\nShareInputState=All\n')
        profile = root / 'profile'
        profile.write_text('[Groups/0]\nDefaultIM=pinyin\n[Groups/0/Items/1]\nName=pinyin\n')
        dictionary = root / 'custom-dictionary'
        dictionary.write_text('keep')
        code = payload('# ubuntu-init WowType configuration')
        self.python(code)
        first = (config.read_text(), profile.read_text())
        timestamps = (config.stat().st_mtime_ns, profile.stat().st_mtime_ns)
        self.python(code)
        self.assertEqual(timestamps, (config.stat().st_mtime_ns, profile.stat().st_mtime_ns))
        self.assertEqual(first, (config.read_text(), profile.read_text()))
        settings = configparser.ConfigParser()
        settings.read(config)
        self.assertTrue(settings['Behavior'].getboolean('ActiveByDefault'))
        self.assertEqual(settings['Behavior']['ShareInputState'], 'All')
        methods = configparser.ConfigParser()
        methods.read(profile)
        self.assertEqual(methods['Groups/0']['DefaultIM'], 'wowtype')
        self.assertEqual([methods[group]['Name'] for group in methods if '/Items/' in group],
                         ['keyboard-us', 'wowtype'])
        self.assertEqual(dictionary.read_text(), 'keep')

    def test_sysbar_installer_selects_verified_release_and_enables_extension(self):
        lib = Path(self.temp.name) / 'sysbar.sh'
        lib.write_text(TEXT[TEXT.index('sysbar_setup() ('):TEXT.index('kimpanel_setup() {')])
        mockbin = Path(self.temp.name) / 'bin'
        mockbin.mkdir()
        for name, body in [('gnome-shell', 'echo "GNOME Shell 50.1"'),
                           ('gnome-extensions', 'echo "$*" >> "$HOME/enabled"')]:
            path = mockbin / name
            path.write_text('#!/bin/sh\n' + body + '\n')
            path.chmod(0o755)
        command = r'''
. "$1"
DE=gnome; ARCH=amd64; TMP="$HOME/tmp"; mkdir -p "$TMP"
download() { printf '%s' '{"tag_name":"v0.3.0","assets":[{"name":"sysbar_0.3.0_amd64.deb","browser_download_url":"https://github.com/Nyakooo/sysbar/releases/download/v0.3.0/sysbar_0.3.0_amd64.deb","digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]}' > "$2"; }
remote_deb_install() { printf '%s\n' "$*" > "$HOME/installed"; }
installed_package_version() { echo 0.3.0; }
sysbar_setup
'''
        subprocess.run(['sh', '-c', command, 'test', str(lib)],
                       env=dict(self.env, PATH=str(mockbin) + ':' + os.environ['PATH']), check=True)
        self.assertIn('sysbar_0.3.0_amd64.deb', (self.home / 'installed').read_text())
        self.assertIn('enable sysbar@nyaco.cn', (self.home / 'enabled').read_text())

    def test_all_embedded_python_compiles(self):
        import re
        for i, (_, code) in enumerate(re.findall(r"<<'(PY[A-Z]*)'\n(.*?)\n\1", TEXT, re.S)):
            compile(code, 'embedded-python-' + str(i), 'exec')

    def test_backup_does_not_overwrite_original(self):
        code = TEXT[TEXT.index('backup_user_file() {'):TEXT.index('\nsysbar_setup() (')]
        lib = Path(self.temp.name) / 'backup.sh'; lib.write_text(code)
        target = self.home / '.xinputrc'; target.write_text('original')
        command = '. "$1"; STATE="$HOME/state"; backup_user_file "$HOME/.xinputrc"'
        for value in ['original', 'changed']:
            target.write_text(value)
            subprocess.run(['sh', '-c', command, 'test', str(lib)], env=self.env, check=True)
        backup = self.home / 'state/desktop-backup/.xinputrc'
        self.assertEqual(backup.read_text(), 'original')


if __name__ == '__main__':
    unittest.main()
