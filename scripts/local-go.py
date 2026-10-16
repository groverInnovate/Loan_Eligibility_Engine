#!/usr/bin/env python3
"""Run project Go commands with local app credentials, never printing secrets."""
import os
from pathlib import Path
import subprocess
import sys
from urllib.parse import quote

root = Path(__file__).resolve().parent.parent
if len(sys.argv) < 2:
    sys.exit("Usage: python3 scripts/local-go.py <go arguments...>")
settings = {}
for line in (root / ".env").read_text().splitlines():
    if line.strip() and not line.lstrip().startswith("#"):
        key, value = line.split("=", 1)
        settings[key.strip()] = value.strip()
password = settings.get("APP_DB_PASSWORD")
if not password:
    sys.exit("APP_DB_PASSWORD is missing from .env")
env = os.environ.copy()
env["DATABASE_URL"] = "postgresql://clickpe_app:" + quote(password, safe="") + "@127.0.0.1:5432/clickpe?sslmode=disable"
env["TEST_DATABASE_URL"] = env["DATABASE_URL"]
env.setdefault("RELAY_WEBHOOK_URL", "http://127.0.0.1:5678/webhook/clickpe-ingestion-receipt")
if settings.get("RELAY_WEBHOOK_TOKEN"):
    env.setdefault("RELAY_WEBHOOK_TOKEN", settings["RELAY_WEBHOOK_TOKEN"])
env.setdefault("GOCACHE", "/tmp/clickpe-go-build")
cache = root / "offline-resources/module-cache"
if cache.is_dir():
    env.setdefault("GOMODCACHE", str(cache))
    env.setdefault("GOPROXY", "off")
env.setdefault("GOTOOLCHAIN", "local")
sys.exit(subprocess.call(["go", *sys.argv[1:]], cwd=root, env=env))
