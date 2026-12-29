---
name: e2e
description: Run Afterdose end-to-end tests, locally against fake sources, against a deployed instance with sub-accounts, or on a throwaway Kubernetes install. Use after any change to Go or web code, before a commit or PR, or when asked to test the app.
---

# Run the end-to-end tests

The repository keeps end-to-end tests only, in `e2e/`. Run them after every change, and report the outcome with the failing step names.

## Local (default)

Builds the binary and runs it against fake Dexcom and CareLink servers.

```bash
(cd web && npm run build) && go vet ./... && go test -count=1 ./e2e
```

On failure, rerun with `-v` to see which step failed. The server log prints after a failure.

## Deployed instance

Runs the access and overlay checks against a running instance, signing in as two sub-accounts.

```bash
set -a; . ./.env.e2e; set +a; go test -count=1 -v -run TestDeployed ./e2e
```

- `.env.e2e` holds the instance URL and sub-account passwords. Source it in the shell only. Never read, print, or copy its contents.
- If `.env.e2e` is missing, tell the user to copy `.env.e2e.example` and fill it in. Do not create accounts yourself.
- Never point it at an instance the user has not named.

## Kubernetes cluster

Builds and pushes the image, installs it into a throwaway namespace on the current `kubectl` context, runs `TestDeployed`, and deletes the namespace.

```bash
./deploy/helm/e2e.sh
```

- Run it only when the user asks for a cluster run. It pushes an image and creates a namespace on their cluster.
- It generates its own sub-account passwords, so it needs no `.env.e2e`.
- `PUSH_REPO`, `PULL_REPO`, and `PULL_SECRET` select another registry. `deploy/helm/lib.sh` and the README list every setting.
- Check `kubectl config current-context` first, and say which cluster you are about to use.

## When a change needs a new check

Add a step to `TestLocal` in `e2e/local_test.go`, or to `checkAccess` in `e2e/checks_test.go` if every instance must pass it. Extend `e2e/fakes_test.go` when the fake sources need new data. Do not add unit tests.
