#!/usr/bin/env python3
"""Copy controlled SES addresses from ignored .env into the application settings."""
import json
from pathlib import Path
import subprocess

root = Path(__file__).resolve().parent.parent
settings = dict(line.split('=',1) for line in (root/'.env').read_text().splitlines() if '=' in line and not line.startswith('#'))
if not settings.get('SES_FROM_EMAIL') or not settings.get('SES_TEST_RECIPIENT'):
    raise SystemExit('Set SES_FROM_EMAIL and SES_TEST_RECIPIENT privately in .env first.')
code = """const fs=require('fs'),{createRequire}=require('module');const x=JSON.parse(fs.readFileSync(0,'utf8'));const p='/usr/local/lib/node_modules/n8n/node_modules/.pnpm';const b=fs.readdirSync(p).find(n=>n.startsWith('n8n-nodes-base@'));const pgp=createRequire(p+'/'+b+'/node_modules/n8n-nodes-base/package.json')('pg-promise')();const db=pgp({host:x.host,ssl:x.ssl?{rejectUnauthorized:true}:undefined,database:'clickpe',user:'clickpe_app',password:x.password});db.none('UPDATE notification_settings SET sender=$1,recipient=$2,enabled=$3',[x.sender,x.recipient,x.enabled]).then(()=>{console.log('Controlled SES targets configured. No jobs released.');pgp.end();}).catch(()=>{console.error('SES configuration failed; check migration/service state.');pgp.end();process.exitCode=1;});"""
payload={'host':settings.get('APP_DB_HOST','postgres'),'ssl':settings.get('APP_DB_SSL','disable')!='disable','password':settings['APP_DB_PASSWORD'],'sender':settings['SES_FROM_EMAIL'],'recipient':settings['SES_TEST_RECIPIENT'],'enabled':settings.get('SES_ENABLED','false').lower()=='true'}
subprocess.run(['docker','compose','exec','-T','n8n','node','-e',code],cwd=root,input=json.dumps(payload).encode(),check=True)
