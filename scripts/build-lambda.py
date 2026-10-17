#!/usr/bin/env python3
"""Build Linux ARM64 Lambda archives; performs no deployment."""
import os
from pathlib import Path
import subprocess
import zipfile
import urllib.request
root=Path(__file__).resolve().parent.parent
ca=root/'tmp/rds.pem'
ca.parent.mkdir(parents=True,exist_ok=True)
if not ca.exists():
    urllib.request.urlretrieve('https://truststore.pki.rds.amazonaws.com/global/global-bundle.pem',ca)
for name in ('api','ingest'):
    target=root/'tmp/build'/name
    target.mkdir(parents=True,exist_ok=True)
    env=dict(os.environ,GOOS='linux',GOARCH='arm64',CGO_ENABLED='0')
    subprocess.run(['python3','scripts/local-go.py','build','-trimpath','-tags','lambda.norpc','-o',str(target/'bootstrap'),'./cmd/'+name],cwd=root,env=env,check=True)
    with zipfile.ZipFile(target.with_suffix('.zip'),'w',zipfile.ZIP_DEFLATED) as archive:
        archive.write(target/'bootstrap','bootstrap')
        archive.write(ca,'rds.pem')
    print(f'Built {name}.zip')

subprocess.run(['python3','scripts/local-go.py','build','-trimpath','-o',str(root/'tmp/build/clickpe'),'./cmd/clickpe'],cwd=root,env=dict(os.environ,GOOS='linux',GOARCH='arm64',CGO_ENABLED='0'),check=True)
print('Built cloud relay CLI')
