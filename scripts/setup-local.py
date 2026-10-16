#!/usr/bin/env python3
"""Create private local credentials once, without printing their values."""
from pathlib import Path
import os
import secrets

root = Path(__file__).resolve().parents[1]
destination = root / ".env"
keys = (
    "POSTGRES_ADMIN_PASSWORD",
    "APP_DB_PASSWORD",
    "N8N_DB_PASSWORD",
    "N8N_ENCRYPTION_KEY",
)

try:
    descriptor = os.open(destination, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
except FileExistsError:
    raise SystemExit(".env already exists; left it unchanged.")

with os.fdopen(descriptor, "w") as output:
    output.write("# Local development credentials. Do not commit or regenerate in place.\n")
    for key in keys:
        output.write(f"{key}={secrets.token_hex(32)}\n")
print("Created .env with independent random credentials and owner-only permissions.")

