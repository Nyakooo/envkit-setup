"""Source the real installer without exceeding Linux's single argument limit."""
import atexit
from pathlib import Path
import shlex
import tempfile

source = (Path(__file__).resolve().parents[1] / 'install-ubuntu.sh').read_text()
with tempfile.NamedTemporaryFile(mode='w', suffix='.sh', delete=False) as lib:
    lib.write(source.split('\n# Single execution entry point.', 1)[0])
atexit.register(Path(lib.name).unlink, missing_ok=True)
FUNCTIONS = '. ' + shlex.quote(lib.name) + '\n'
