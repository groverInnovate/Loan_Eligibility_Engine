#!/usr/bin/env python3
"""Test the n8n evaluator and SQL pruning in an isolated PostgreSQL schema."""
import json
from pathlib import Path
import subprocess

root = Path(__file__).resolve().parent.parent
settings = dict(line.split("=", 1) for line in (root / ".env").read_text().splitlines()
                if "=" in line and not line.startswith("#"))
payload = {
    "workflow": json.loads((root / "n8n/workflows/prefilter-page.json").read_text()),
    "evaluator": (root / "n8n/src/evaluate-eligibility.js").read_text(),
    "sql": (root / "n8n/sql/prefilter-page.sql").read_text(),
    "migrations": [p.read_text() for p in sorted((root / "internal/database/migrations").glob("*.sql"))],
    "password": settings["APP_DB_PASSWORD"],
    "sources": [],
    "notification_prepare": json.loads((root / "n8n/workflows/notification-prepare.json").read_text()),
    "notification_send": json.loads((root / "n8n/workflows/notification-send.json").read_text()),
    "interpretation_workflow": json.loads((root / "n8n/workflows/source-interpretation.json").read_text()),
}
for lender in ("icici", "hdfc", "bajaj"):
    source = {
        "workflow": json.loads((root / f"n8n/workflows/{lender}-discovery.json").read_text()),
        "extractor": (root / f"n8n/src/{lender}-extract.js").read_text(),
    }
    for section in ("eligibility", "rates", "types"):
        path = root / f"n8n/tests/fixtures/{lender}-{section}.html"
        if path.exists():
            source[section] = path.read_text()
    payload["sources"].append(source)
subprocess.run(["docker", "compose", "exec", "-T", "n8n", "node", "-e",
                (root / "n8n/tests/test-eligibility.js").read_text()],
               cwd=root, input=json.dumps(payload).encode(), check=True)
