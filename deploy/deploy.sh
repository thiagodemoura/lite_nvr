#!/usr/bin/env bash
# Publica o LiteNVR no cluster usando os dados do arquivo .env da raiz do repositório
# (PUBLIC_URL, GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET, GOOGLE_ALLOW_LIST).
#
# Uso:
#   IMAGE_TAG=sha-abc1234 bash deploy/deploy.sh
#   DRY_RUN=1 IMAGE_TAG=sha-abc1234 bash deploy/deploy.sh   # só confere o que seria aplicado
#
# Variáveis opcionais: ENV_FILE (padrão .env), NAMESPACE (cameras), RELEASE (nvr),
# TLS_SECRET (nvr-litenvr-tls; usado quando PUBLIC_URL é https).
# O client secret NÃO vai na linha de comando: é escrito num arquivo temporário (0600) apagado ao sair.
# O Helm guarda os valores informados no Secret da própria release.
set -euo pipefail
cd "$(dirname "$0")/.."

ENV_FILE="${ENV_FILE:-.env}"
NAMESPACE="${NAMESPACE:-cameras}"
RELEASE="${RELEASE:-nvr}"
TLS_SECRET="${TLS_SECRET:-nvr-litenvr-tls}"
: "${IMAGE_TAG:?defina IMAGE_TAG (ex.: IMAGE_TAG=sha-abc1234)}"
[ -f "$ENV_FILE" ] || { echo "arquivo $ENV_FILE não encontrado" >&2; exit 1; }

# Lê CHAVE=valor sem executar o arquivo (senhas podem ter $, espaços ou aspas).
get() {
  grep -E "^$1=" "$ENV_FILE" | tail -1 | cut -d= -f2- | tr -d '\r' | sed -e 's/^"\(.*\)"$/\1/' -e "s/^'\(.*\)'\$/\1/"
}
for v in PUBLIC_URL GOOGLE_CLIENT_ID GOOGLE_CLIENT_SECRET GOOGLE_ALLOW_LIST; do
  export "$v=$(get "$v")"
  [ -n "${!v}" ] || { echo "falta $v em $ENV_FILE" >&2; exit 1; }
done
export IMAGE_TAG TLS_SECRET

VALUES="$(mktemp)"
trap 'rm -f "$VALUES"' EXIT
chmod 600 "$VALUES"
# python3 no Linux/macOS; "python" no Windows (onde python3 pode ser só um atalho da Microsoft Store)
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
  echo "dry run ok: o chart renderiza com os dados de $ENV_FILE (nada foi aplicado)"
  exit 0
fi

case "$PUBLIC_URL" in https://*)
  kubectl -n "$NAMESPACE" get secret "$TLS_SECRET" >/dev/null 2>&1 || {
    echo "falta o Secret TLS '$TLS_SECRET' em $NAMESPACE. Crie com:" >&2
    echo "  openssl req -x509 -nodes -newkey rsa:2048 -days 825 -keyout tls.key -out tls.crt -subj \"/CN=<host>\" -addext \"subjectAltName=DNS:<host>\"" >&2
    echo "  kubectl -n $NAMESPACE create secret tls $TLS_SECRET --cert=tls.crt --key=tls.key" >&2
    exit 1
  } ;;
esac

helm upgrade --install "$RELEASE" charts/litenvr -n "$NAMESPACE" --reuse-values \
  -f deploy/values-aries.yaml -f "$VALUES" --wait --timeout 5m
kubectl -n "$NAMESPACE" get pods
