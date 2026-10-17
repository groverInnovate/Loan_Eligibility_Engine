#!/usr/bin/env python3
"""Run extraction and isolated PostgreSQL checks with n8n's bundled libraries."""
import json
from pathlib import Path
import subprocess
import sys

root = Path(__file__).resolve().parent.parent
lender = sys.argv[1] if len(sys.argv) > 1 else "icici"
if lender not in ("icici", "bajaj", "hdfc"):
    sys.exit("Usage: test-discovery.py [icici|bajaj|hdfc]")
settings = dict(line.split("=", 1) for line in (root / ".env").read_text().splitlines()
                if "=" in line and not line.startswith("#"))
payload = {
    "lender": lender,
    "workflow": json.loads((root / f"n8n/workflows/{lender}-discovery.json").read_text()),
    "extractor": (root / f"n8n/src/{lender}-extract.js").read_text(),
    "eligibility": (root / f"n8n/tests/fixtures/{lender}-eligibility.html").read_text(),
    "rates": (root / f"n8n/tests/fixtures/{lender}-rates.html").read_text(),
    "migration": (root / "internal/database/migrations/004_loan_products.sql").read_text(),
    "password": settings["APP_DB_PASSWORD"],
}
if lender == "hdfc":
    payload["types"] = (root / "n8n/tests/fixtures/hdfc-types.html").read_text()
subprocess.run(["docker", "compose", "exec", "-T", "n8n", "node", "-e",
                (root / "n8n/tests/test-discovery.js").read_text()],
               cwd=root, input=json.dumps(payload).encode(), check=True)
