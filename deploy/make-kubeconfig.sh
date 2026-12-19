#!/usr/bin/env bash
# Gera um kubeconfig só com a conta github-deployer (namespace cameras).
#
# Uso (com o seu kubeconfig de admin ativo):
#   KUBECONFIG=~/.kube/config-aries ./deploy/make-kubeconfig.sh > kubeconfig-github.yaml
#   base64 -w0 kubeconfig-github.yaml     # cole o resultado no segredo KUBECONFIG_B64
#
# SERVER: endereço da API vista pelo runner via Tailscale. Use o IP da LAN
# (rota do subnet router), não um nome que só resolve dentro de casa.
#   SERVER=https://192.168.88.10:6443 ./deploy/make-kubeconfig.sh
set -euo pipefail

NS=cameras
SA=github-deployer
SECRET=github-deployer-token

SERVER="${SERVER:-$(kubectl config view --minify -o jsonpath='{.clusters[0].cluster.server}')}"
CA="$(kubectl -n "$NS" get secret "$SECRET" -o jsonpath='{.data.ca\.crt}')"
TOKEN="$(kubectl -n "$NS" get secret "$SECRET" -o jsonpath='{.data.token}' | base64 -d)"

if [ -z "$TOKEN" ]; then
  echo "token vazio: rode antes 'kubectl apply -f deploy/rbac.yaml' e espere alguns segundos" >&2
  exit 1
fi
case "$SERVER" in
  *127.0.0.1*|*localhost*) echo "aviso: SERVER=$SERVER não é alcançável pelo GitHub; defina SERVER=https://<IP-da-LAN>:6443" >&2 ;;
esac

cat <<EOF
apiVersion: v1
kind: Config
clusters:
  - name: aries
    cluster:
      server: ${SERVER}
      certificate-authority-data: ${CA}
users:
  - name: ${SA}
    user:
      token: ${TOKEN}
contexts:
  - name: github@aries
    context:
      cluster: aries
      user: ${SA}
      namespace: ${NS}
current-context: github@aries
EOF
