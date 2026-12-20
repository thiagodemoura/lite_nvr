#!/usr/bin/env bash
# Generates a kubeconfig with only the github-deployer account (namespace cameras).
#
# Usage (with your admin kubeconfig active):
#   KUBECONFIG=~/.kube/config-aries ./deploy/make-kubeconfig.sh > kubeconfig-github.yaml
#   base64 -w0 kubeconfig-github.yaml     # paste the result into the KUBECONFIG_B64 secret
#
# SERVER: the API address as the runner sees it over Tailscale. Use the LAN IP
# (the subnet router's route), not a name that only resolves inside the house.
#   SERVER=https://192.168.88.10:6443 ./deploy/make-kubeconfig.sh
set -euo pipefail

NS=cameras
SA=github-deployer
SECRET=github-deployer-token

SERVER="${SERVER:-$(kubectl config view --minify -o jsonpath='{.clusters[0].cluster.server}')}"
CA="$(kubectl -n "$NS" get secret "$SECRET" -o jsonpath='{.data.ca\.crt}')"
TOKEN="$(kubectl -n "$NS" get secret "$SECRET" -o jsonpath='{.data.token}' | base64 -d)"

if [ -z "$TOKEN" ]; then
  echo "empty token: run 'kubectl apply -f deploy/rbac.yaml' first and wait a few seconds" >&2
  exit 1
fi
case "$SERVER" in
  *127.0.0.1*|*localhost*) echo "warning: SERVER=$SERVER is not reachable from GitHub; set SERVER=https://<LAN-IP>:6443" >&2 ;;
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
