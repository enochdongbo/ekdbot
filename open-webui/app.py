import os
import sys
import traceback
from pathlib import Path

ROOT = Path(__file__).resolve().parent
sys.path.insert(0, str(ROOT / "backend"))

os.environ.setdefault("DATA_DIR", "/tmp/open-webui-data")
os.environ.setdefault("FRONTEND_BUILD_DIR", str(ROOT / "build"))

try:
    from open_webui.main import app
except Exception as exc:
    frames = traceback.extract_tb(exc.__traceback__)
    locations = " -> ".join(f"{frame.filename}:{frame.lineno}" for frame in frames)
    print(f"Open WebUI import failed ({type(exc).__name__}) at {locations}", flush=True)
    raise

__all__ = ["app"]
