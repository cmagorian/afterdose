#!/usr/bin/env bash
#
# Build the image, install it into a throwaway namespace, run TestDeployed
# through a port-forward, then remove the namespace.
#
# Image settings are in lib.sh. Also optional:
#   PULL_SECRET  NAMESPACE/NAME of a pull secret to copy into the test namespace
#   KEEP=1       leave the namespace up for inspection

set -euo pipefail
cd "$(dirname "$0")/../.."
. deploy/helm/lib.sh

NS=afterdose-e2e-$(date +%s)
RELEASE=overlay

echo "context $(kubectl config current-context), namespace $NS"
push_image

# Every step runs, whatever the one before it returns.

cleanup() {
  set +e
  stop_forward
  [ "${KEEP:-}" = 1 ] && { echo "kept namespace $NS"; return; }
  helm uninstall "$RELEASE" -n "$NS" --wait >/dev/null 2>&1
  kubectl delete namespace "$NS" --wait=false >/dev/null
  echo "removed namespace $NS"
}
trap cleanup EXIT

kubectl create namespace "$NS" >/dev/null
kubectl label namespace "$NS" app.kubernetes.io/part-of=afterdose-e2e >/dev/null

# Copy the pull secret without printing it.

PULL_SECRETS='[]'
if [ -n "${PULL_SECRET:-}" ]; then
  kubectl get secret "${PULL_SECRET#*/}" -n "${PULL_SECRET%%/*}" -o json \
    | jq '{apiVersion, kind, type, data, metadata: {name: .metadata.name}}' \
    | kubectl apply -n "$NS" -f - >/dev/null
  PULL_SECRETS="[{name: ${PULL_SECRET#*/}}]"
fi

# Fresh passwords per run. They reach helm on stdin and the test through the environment.

export E2E_CLINICIAN_EMAIL=e2e-clinician@example.test
export E2E_PATIENT_EMAIL=e2e-patient@example.test
export E2E_CLINICIAN_PASSWORD=$(openssl rand -base64 18)
export E2E_PATIENT_PASSWORD=$(openssl rand -base64 18)

helm install "$RELEASE" deploy/helm/afterdose -n "$NS" --wait --timeout 3m -f - >/dev/null <<EOF
image: {repository: "$PULL_REPO", tag: "$TAG"}
imagePullSecrets: $PULL_SECRETS
persistence: {enabled: false}
accounts:
  clinician: {email: "$E2E_CLINICIAN_EMAIL", name: "E2E Clinician", password: "$E2E_CLINICIAN_PASSWORD"}
  patient: {email: "$E2E_PATIENT_EMAIL", name: "Jane Doe", password: "$E2E_PATIENT_PASSWORD"}
EOF

forward "$NS" "$RELEASE"
E2E_BASE_URL=http://127.0.0.1:$PORT go test -count=1 -v -run TestDeployed ./e2e
