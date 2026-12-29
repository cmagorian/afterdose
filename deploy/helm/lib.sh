# Sourced by e2e.sh and deploy.sh. Picks where the image goes, pushes it,
# and port-forwards to the Service.
#
# Settings come from the environment, then from registry.local.env, which git ignores:
#   PUSH_REPO    where this machine pushes the image   (required, e.g. ghcr.io/OWNER/afterdose)
#   PULL_REPO    where the cluster pulls it from        (default: PUSH_REPO)
#   BUILDER      docker buildx builder                  (default: the current one)
#   PLATFORM     node platform                          (default: linux/amd64)

if [ -f deploy/helm/registry.local.env ]; then
  . deploy/helm/registry.local.env
fi
: "${PUSH_REPO:?set PUSH_REPO to a registry you can push to, e.g. ghcr.io/OWNER/afterdose}"
PULL_REPO=${PULL_REPO:-$PUSH_REPO}
PLATFORM=${PLATFORM:-linux/amd64}

# The commit, with -dirty when the tree has uncommitted changes.

TAG=$(git rev-parse --short HEAD)$([ -z "$(git status --porcelain)" ] || echo -dirty)

push_image() {
  echo "image   $PUSH_REPO:$TAG (cluster pulls $PULL_REPO:$TAG)"
  docker buildx build ${BUILDER:+--builder "$BUILDER"} --platform "$PLATFORM" \
    --tag "$PUSH_REPO:$TAG" --push .
}

# forward NAMESPACE SERVICE port-forwards to a free local port, sets PORT and
# FORWARD, and waits until / answers.

forward() {
  PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("", 0)); print(s.getsockname()[1])')
  kubectl port-forward -n "$1" "svc/$2" "$PORT:8080" >/dev/null &
  FORWARD=$!
  for _ in $(seq 60); do
    curl -fs -o /dev/null "http://127.0.0.1:$PORT/" && return
    sleep 0.5
  done
  echo "svc/$2 in $1 did not answer on port $PORT" >&2
  return 1
}

# Safe in an EXIT trap under set -e. wait returns 143 for the killed forward.

stop_forward() {
  [ -z "${FORWARD:-}" ] && return 0
  kill "$FORWARD" 2>/dev/null || true
  wait "$FORWARD" 2>/dev/null || true
}
