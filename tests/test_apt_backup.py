from pathlib import Path
import subprocess
import tempfile
import unittest


class AptBackupTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.source = self.root / 'ubuntu.sources'
        self.backup = self.root / 'ubuntu.sources.original'
        code = (Path(__file__).resolve().parents[1] / 'install-ubuntu.sh').read_text()
        code = code.split('\n# Single execution entry point.')[0]
        script = self.root / 'test.sh'
        script.write_text(code.replace('/etc/apt/sources.list.d/ubuntu.sources', str(self.source)) + '''
trap - EXIT
STATE=$1 TMP=$1 ARCH=amd64 CODENAME=noble
mirror_probe() { return 1; }
sudo() {
  if [ "$1" = tee ] && [ -e "$STATE/interrupt" ]; then
    head -c 12 > "$2"
    return 1
  fi
  "$@"
}
set_mirror
''')
        self.command = ['sh', script, self.root]

    def run_setup(self):
        subprocess.run(self.command, check=True, capture_output=True)

    def test_interrupted_write_keeps_source_and_backup(self):
        self.source.write_text('original')
        interrupt = self.root / 'interrupt'
        interrupt.touch()
        with self.assertRaises(subprocess.CalledProcessError):
            self.run_setup()
        self.assertEqual(self.source.read_text(), 'original')
        self.assertEqual(self.backup.read_text(), 'original')
        interrupt.unlink()
        self.run_setup()
        self.assertEqual(self.backup.read_text(), 'original')
        self.assertIn('noble-security', self.source.read_text())

    def test_retry_after_source_replaced_before_completion_marker(self):
        self.source.write_text('original')
        self.run_setup()
        (self.root / 'source-configured').unlink()
        self.run_setup()
        self.assertEqual(self.backup.read_text(), 'original')

    def test_retry_after_initially_absent_source(self):
        self.run_setup()
        (self.root / 'source-configured').unlink()
        self.run_setup()
        self.assertFalse(self.backup.exists())
        self.assertTrue((self.root / 'no-original-source').exists())

    def test_existing_readers_retain_complete_original(self):
        self.source.write_text('original')
        with self.source.open() as reader:
            self.run_setup()
            self.assertEqual(reader.read(), 'original')
        self.assertIn('noble-security', self.source.read_text())
