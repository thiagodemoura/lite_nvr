#!/usr/bin/env bash
# Deploys LiteNVR to the cluster using the data in the .env file at the repository root
# (PUBLIC_URL, GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET, GOOGLE_ALLOW_LIST).
#
# Usage:
#   IMAGE_TAG=sha-abc1234 bash deploy/deploy.sh
#   DRY_RUN=1 IMAGE_TAG=sha-abc1234 bash deploy/deploy.sh   # only checks what would be applied
#
# Optional variables: ENV_FILE (default .env), NAMESPACE (cameras), RELEASE (nvr),
# TLS_SECRET (nvr-litenvr-tls; used when PUBLIC_URL is https).
# The client secret is NOT put on the command line: it is written to a temporary file (0600) deleted on exit.
# Helm stores the supplied values in the release's own Secret.
set -euo pipefail
cd "$(dirname "$0")/.."

ENV_FILE="${ENV_FILE:-.env}"
NAMESPACE="${NAMESPACE:-cameras}"
RELEASE="${RELEASE:-nvr}"
TLS_SECRET="${TLS_SECRET:-nvr-litenvr-tls}"
: "${IMAGE_TAG:?set IMAGE_TAG (e.g. IMAGE_TAG=sha-abc1234)}"
[ -f "$ENV_FILE" ] || { echo "file $ENV_FILE not found" >&2; exit 1; }

# Reads KEY=value without executing the file (passwords may contain $, spaces or quotes).
get() {
  grep -E "^$1=" "$ENV_FILE" | tail -1 | cut -d= -f2- | tr -d '\r' | sed -e 's/^"\(.*\)"$/\1/' -e "s/^'\(.*\)'\$/\1/"
}
for v in PUBLIC_URL GOOGLE_CLIENT_ID GOOGLE_CLIENT_SECRET GOOGLE_ALLOW_LIST; do
  export "$v=$(get "$v")"
  [ -n "${!v}" ] || { echo "$v is missing from $ENV_FILE" >&2; exit 1; }
done
export IMAGE_TAG TLS_SECRET

VALUES="$(mktemp)"
trap 'rm -f "$VALUES"' EXIT
chmod 600 "$VALUES"
# python3 on Linux/macOS; "python" on Windows (where python3 may be just a Microsoft Store shortcut)
PY=python3
"$PY" -c 'import sys' >/dev/null 2>&1 || PY=python
"$PY" - >"$VALUES" <<'PY'
import json, os, re
url = os.environ["PUBLIC_URL"].rstrip("/")
host = re.sub(r"^[a-z]+://", "", url).split("/")[0]
emails = [e for e in re.split(r"[\s,;]+", os.environ["GOOGLE_ALLOW_LIST"]) if e]
values = {
    "image": {"tag": os.environ["IMAGE_TAG"]},
    "ingress": {"host": host},
    "auth": {"google": {
        "enabled": True,
        "clientId": os.environ["GOOGLE_CLIENT_ID"],
        "clientSecret": os.environ["GOOGLE_CLIENT_SECRET"],
        "redirectUrl": url + "/login/oauth2/code/google",
        "allowedEmails": emails,
    }},
}
if url.startswith("https://"):
    values["ingress"]["tls"] = [{"secretName": os.environ["TLS_SECRET"], "hosts": [host]}]
print(json.dumps(values))
PY

if [ "${DRY_RUN:-}" = "1" ]; then
  helm template "$RELEASE" charts/litenvr -n "$NAMESPACE" -f deploy/values-aries.yaml -f "$VALUES" >/dev/null
  echo "dry run ok: the chart renders with the data from $ENV_FILE (nothing was applied)"
  exit 0
fi

case "$PUBLIC_URL" in https://*)
  kubectl -n "$NAMESPACE" get secret "$TLS_SECRET" >/dev/null 2>&1 || {
    echo "the TLS Secret '$TLS_SECRET' is missing in $NAMESPACE. Create it with:" >&2
    echo "  openssl req -x509 -nodes -newkey rsa:2048 -days 825 -keyout tls.key -out tls.crt -subj \"/CN=<host>\" -addext \"subjectAltName=DNS:<host>\"" >&2
    echo "  kubectl -n $NAMESPACE create secret tls $TLS_SECRET --cert=tls.crt --key=tls.key" >&2
    exit 1
  } ;;
esac

helm upgrade --install "$RELEASE" charts/litenvr -n "$NAMESPACE" --reuse-values \
  -f deploy/values-aries.yaml -f "$VALUES" --wait --timeout 5m
kubectl -n "$NAMESPACE" get pods
