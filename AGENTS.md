# Rules for agents working in this repository

## What this is

Afterdose is a web app that overlays Dexcom G7 glucose and smart-pen insulin doses on one chart per patient. A nightly job pulls linked sources with each patient's consent. The Go binary serves the JSON API and the built web client. A second binary, `cmd/agent`, runs on a patient's own computer and sends their CareLink doses to the API.

## Data flow

One set of structs in `internal/model` is the table, the API body, and the TypeScript type.

```
source API ─► Source.Pull ─► model.Batch ─► store.SaveBatch ─► Postgres/SQLite
                                                                     │
web client ◄─ generated types ◄─ JSON ◄─ api handler ◄─ store.Overlay ┘
```

- Never add a separate DTO, view model, or mapper. If the client must not see a field, tag it `json:"-"` in `internal/model`.
- Changes to `internal/model`, `internal/store`, `internal/source/source.go`, `internal/wall`, `internal/config`, and `cmd/` touch every other package. Make them deliberately and run the full end-to-end suite after.

## Style

- Simple, readable Go. Short functions with one job each.
- Reuse before you write. Read `internal/store/store.go` and `internal/model/model.go` first.
- Prefer transformations over branches. Use lookup tables (maps, slices of structs) and small generic helpers instead of `if`/`switch` chains.
- No special-case handling for one source, one user, or one record. If a case seems to need it, stop and report it.
- Normal Go error handling (`if err != nil`) is fine.
- Comments are short, present tense, and describe current behavior. One blank line before and after a comment block.
- `gofmt` and `go vet` must pass.

## Time

Readings and doses carry wall-clock time, the phone's local clock in UTC form with no offset. Parse with `wall.Parse` and convert with `wall.Of`. When a source gives UTC and records the offset, use `wall.At`. Never guess an offset, and refuse a dose that has none.

## Testing

- The repository keeps end-to-end tests only, in `e2e/`. Do not commit unit tests.
- A throwaway unit test is fine while you work. Delete it before you commit.
- Run the suite after every change. The `e2e` skill in `.claude/skills/e2e/` has the commands.

| Test | Runs against |
|---|---|
| `TestLocal` | The built binaries, with fake Dexcom and CareLink servers from `e2e/fakes_test.go` |
| `TestDeployed` | A running instance, signing in as the sub-accounts in `.env.e2e` |
| `TestDeployed` via `deploy/helm/e2e.sh` | A throwaway Helm install on the current `kubectl` context. Run only when the user asks. |

- A new behavior gets a new step in `TestLocal`, or in `checkAccess` when every instance must pass it.
- Check that a new step can fail. Break the behavior once, watch the step fail, and restore it.

## Deploying

The `deploy` skill in `.claude/skills/deploy/` deploys to the user's cluster with Helm. Deploy only when the user asks.

## Safety

- Never sign in to a real Dexcom or MiniMed account, and never call a real Dexcom or Medtronic host from tests or while you work.
- Only a patient runs `glucose-agent` against the real CareLink, on their own account. When you run it, set `AGENT_DIR`, `AGENT_DIRECTORY_URL`, and `AGENT_REPORTS_URL` to a temporary folder and the fakes, as `e2e/agent_test.go` does.
- Never read an agent's `state.json` or a `logindata.json`. Both hold live sign-ins.
- Never read, print, log, or commit a secret, token, or the contents of `.env` or `.env.e2e`. Source them in the shell only.
- Test data is synthetic. Use the name "Jane Doe" and made-up values.

## Your report

List files changed, the test command, its output, and any rule you could not follow.
