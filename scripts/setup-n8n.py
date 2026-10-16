#!/usr/bin/env python3
"""Import the local receipt workflow and encrypted credentials through n8n CLI."""
import json
from pathlib import Path
import secrets
import subprocess

root = Path(__file__).resolve().parent.parent
env_file = root / ".env"
settings = dict(line.split("=", 1) for line in env_file.read_text().splitlines()
                if "=" in line and not line.startswith("#"))
if not settings.get("RELAY_WEBHOOK_TOKEN"):
    settings["RELAY_WEBHOOK_TOKEN"] = secrets.token_hex(32)
    with env_file.open("a") as output:
        output.write("\nRELAY_WEBHOOK_TOKEN=" + settings["RELAY_WEBHOOK_TOKEN"] + "\n")

credentials = [
    {"id": "clickpeAppPostgres", "name": "Clickpe application PostgreSQL", "type": "postgres",
     "data": {"host": "postgres", "port": 5432, "database": "clickpe", "user": "clickpe_app",
              "password": settings["APP_DB_PASSWORD"], "ssl": "disable", "maxConnections": 3}},
    {"id": "clickpeWebhookAuth", "name": "Clickpe ingestion webhook", "type": "httpHeaderAuth",
     "data": {"name": "X-Clickpe-Token", "value": settings["RELAY_WEBHOOK_TOKEN"]}},
]

def n8n(*args, payload=None):
    subprocess.run(["docker", "compose", "exec", "-T", "n8n", "n8n", *args],
                   input=payload, cwd=root, check=True)

n8n("import:credentials", "--input=/dev/stdin", payload=json.dumps(credentials).encode())
n8n("import:workflow", "--input=/dev/stdin",
    payload=(root / "n8n/workflows/ingestion-receipt.json").read_bytes())
n8n("publish:workflow", "--id=clickpeIngestionReceipt")
subprocess.run(["docker", "compose", "restart", "n8n"], cwd=root, check=True)
print("Receipt workflow published. Wait for n8n readiness before starting the relay.")
