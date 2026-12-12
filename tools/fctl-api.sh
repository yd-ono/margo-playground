#!/bin/bash
# Calls the flightctl REST API with the WFM gateway's service identity.
# Usage: tools/fctl-api.sh GET /api/v1/devices [json-body]
set -euo pipefail
M=$(cd "$(dirname "$0")/.." && pwd)/.state
TOKEN=$(sudo python3 - "$M/margo/data/pki/oidc-signing.key" <<'PY'
import sys, json, base64, time, hashlib, subprocess
key = sys.argv[1]
b64 = lambda b: base64.urlsafe_b64encode(b).rstrip(b'=').decode()
pub = subprocess.run(['openssl','rsa','-in',key,'-pubout','-outform','DER'],capture_output=True).stdout
kid = b64(hashlib.sha256(pub).digest()[:8])
now = int(time.time())
h = b64(json.dumps({"alg":"RS256","typ":"JWT","kid":kid}).encode())
c = b64(json.dumps({"iss":"http://margo-gateway:8090/oidc","sub":"margo-operator","aud":["flightctl-client"],"azp":"flightctl-client",
  "iat":now,"nbf":now-60,"exp":now+600,"preferred_username":"margo-operator","roles":["flightctl-admin"]}).encode())
sig = subprocess.run(['openssl','dgst','-sha256','-sign',key],input=f"{h}.{c}".encode(),capture_output=True).stdout
print(f"{h}.{c}.{b64(sig)}")
PY
)
curl -sk -X "$1" -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' ${3:+-d "$3"} "https://127.0.0.1:3443$2"
