---
name: deploy
description: Deploy Afterdose to the user's Kubernetes cluster with Helm, roll a deploy back, or check on the deployed instance and its nightly sync. Use when the user asks to deploy, ship to the cluster, upgrade, or roll back.
---

# Deploy to the cluster

`deploy/helm/deploy.sh` builds and pushes the current commit's image, then runs `helm upgrade --install` into the `afterdose` namespace. It waits for the rollout and checks that `/` answers through a port-forward.

## Before you deploy

- Deploy only when the user asks. The instance holds patient data.
- Run `kubectl config current-context` and name the cluster to the user.
- Commit first. The script refuses uncommitted changes, so every revision maps to a commit.
- Run the local suite from the `e2e` skill. Run the cluster e2e too if the chart changed.

## Deploy

```bash
./deploy/helm/deploy.sh
```

- Report the commit, the Helm revision, and the rollback command the script prints.
- `deploy/helm/values.local.yaml` sets the hostname, `BASE_URL`, and storage. Git ignores it. Without it the instance has no Ingress, and the user reaches it through port-forward.
- Registry settings (`PUSH_REPO`, `PULL_REPO`) are listed in `deploy/helm/lib.sh`. This cluster's values go in `deploy/helm/registry.local.env`, which git ignores.

To rehearse a deploy without touching the real instance:

```bash
NS=glucose-deploy-test ./deploy/helm/deploy.sh --set persistence.enabled=false
```

```bash
helm uninstall overlay -n glucose-deploy-test; kubectl delete namespace glucose-deploy-test
```

## Check it

```bash
kubectl port-forward -n afterdose svc/overlay 8080:8080
```

- If `.env.e2e` points at the instance, run `TestDeployed` from the `e2e` skill.
- Nightly sync: `kubectl get jobs -n afterdose` shows each trigger. The sync itself runs in the app, so its result is in `kubectl logs deploy/overlay -n afterdose`, ending in `sync: done`.
- Sync now: `kubectl create job --from=cronjob/overlay-sync sync-now -n afterdose`.

## Roll back

```bash
helm history overlay -n afterdose
```

```bash
helm rollback overlay REVISION -n afterdose --wait
```

A rollback restores the chart and the image. It never restores data.

## Steps the user runs

These handle secrets or passwords. Give the user the command and let them run it. Never run them, and never read, print, or store the values.

| Step | When |
|---|---|
| TLS secret | Once, before setting `ingress.host` |
| Dexcom credentials | Once, then after each rotation |
| Add a user | For each clinician or patient |
| Upload a CareLink export | Until CareLink can sync. The patient page has an "Upload export" button. |
| Back up the encryption key | Once, after the first deploy |

TLS secret:

```bash
kubectl create secret tls afterdose-tls -n afterdose --cert=CERT.pem --key=KEY.pem
```

Dexcom credentials, then a restart so the pod reads them:

```bash
read -rp 'Dexcom client ID: ' ID; read -rsp 'Dexcom client secret: ' SECRET; echo; printf 'DEXCOM_CLIENT_ID=%s\nDEXCOM_CLIENT_SECRET=%s\n' "$ID" "$SECRET" | kubectl create secret generic overlay-sources -n afterdose --from-env-file=/dev/stdin; unset ID SECRET
```

```bash
kubectl rollout restart deploy/overlay -n afterdose
```

Add a user. The role is `clinician` or `patient`, and the password goes in on stdin:

```bash
read -rsp 'Password: ' PW; echo; printf '%s\n' "$PW" | kubectl exec -i -n afterdose deploy/overlay -c overlay -- /overlay adduser EMAIL "FULL NAME" ROLE; unset PW
```

Back up the encryption key. The `overlay` Secret holds `SECRET_KEY`, which decrypts stored Dexcom tokens. Losing it means every patient must link again.

```bash
kubectl get secret overlay -n afterdose -o yaml > SAFE_PLACE/afterdose-secret.yaml
```

## Never

- Never delete the `overlay-data` PVC or the `overlay` Secret unless the user asks in plain words. `helm uninstall` keeps both on purpose.
- Never deploy to a context or namespace the user has not named.
