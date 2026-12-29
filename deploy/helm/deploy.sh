#!/usr/bin/env bash
#
# Deploy the current commit to the current kubectl context with Helm, then
# check that it serves.
#
# Image settings are in lib.sh. Also optional:
#   NS       namespace     (default: afterdose)
#   VALUES   values file   (default: deploy/helm/values.local.yaml, when it exists)
#
# Extra arguments go to helm upgrade, e.g. --set persistence.enabled=false.

set -euo pipefail
cd "$(dirname "$0")/../.."
. deploy/helm/lib.sh

NS=${NS:-afterdose}
RELEASE=overlay
VALUES=${VALUES:-deploy/helm/values.local.yaml}
[ -f "$VALUES" ] || VALUES=/dev/null

# Each deploy is one commit, so a revision always names the code it ran.

case $TAG in *-dirty)
  echo "commit or stash your changes first" >&2
  exit 1
esac

echo "context $(kubectl config current-context), namespace $NS, values $VALUES"
push_image

helm upgrade --install "$RELEASE" deploy/helm/afterdose -n "$NS" --create-namespace \
  --wait --timeout 5m --values "$VALUES" \
  --set-string image.repository="$PULL_REPO",image.tag="$TAG" "$@" >/dev/null

trap stop_forward EXIT
forward "$NS" "$RELEASE"

REVISION=$(helm history "$RELEASE" -n "$NS" --max 1 -o json | jq -r '.[0].revision')
echo "deployed $TAG as revision $REVISION in $NS. Roll back with: helm rollback $RELEASE -n $NS"
