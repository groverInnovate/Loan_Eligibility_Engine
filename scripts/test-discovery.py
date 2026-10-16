#!/usr/bin/env python3
"""Run extraction and isolated PostgreSQL checks with n8n's bundled libraries."""
import json
from pathlib import Path
import subprocess

root = Path(__file__).resolve().parent.parent
settings = dict(line.split("=", 1) for line in (root / ".env").read_text().splitlines()
                if "=" in line and not line.startswith("#"))
payload = {
    "workflow": json.loads((root / "n8n/workflows/icici-discovery.json").read_text()),
    "extractor": (root / "n8n/icici-extract.js").read_text(),
    "eligibility": (root / "n8n/testdata/icici-eligibility.html").read_text(),
    "rates": (root / "n8n/testdata/icici-rates.html").read_text(),
    "migration": (root / "internal/database/migrations/004_loan_products.sql").read_text(),
    "password": settings["APP_DB_PASSWORD"],
}
subprocess.run(["docker", "compose", "exec", "-T", "n8n", "node", "-e",
                (root / "n8n/test-discovery.js").read_text()],
               cwd=root, input=json.dumps(payload).encode(), check=True)
