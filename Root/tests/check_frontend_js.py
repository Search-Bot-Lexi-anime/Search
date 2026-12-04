import pathlib
import re
import subprocess
import tempfile

ROOT = pathlib.Path(__file__).resolve().parents[2]
for relative in ("Frontend/index.html", "Frontend/admin.html"):
    html = (ROOT / relative).read_text(encoding="utf-8")
    scripts = re.findall(r"<script(?![^>]*\\bsrc=)[^>]*>([\\s\\S]*?)</script>", html, flags=re.I)
    for script in scripts:
        if not script.strip():
            continue
        with tempfile.NamedTemporaryFile("w", suffix=".js", encoding="utf-8") as handle:
            handle.write(script)
            handle.flush()
            subprocess.run(["node", "--check", handle.name], check=True)
