"""Vercel entrypoint for the Flask app stored under Root/."""
import sys
from pathlib import Path

REPOSITORY_ROOT = Path(__file__).resolve().parent
BACKEND_ROOT = REPOSITORY_ROOT / "Root"
sys.path.insert(0, str(BACKEND_ROOT))

from Root.main import health_app as app  # noqa: E402
