import { useState } from "react";
import { DayChart } from "../chart/DayChart";
import { formatDate, groupByDay, periodRange } from "../chart/transform";
import { AgentPanel } from "../components/AgentPanel";
import { StatsPanel } from "../components/StatsPanel";
import { StatusChip } from "../components/StatusChip";
import type { Overlay } from "../model";
import { type SourceState, sourceStates, useSources } from "../sources";
import { useLoad, useSession } from "../useLoad";

const PERIODS = [7, 14, 28];
const DEFAULT_PERIOD = 14;

// Asks for consent, then sends the browser to the source's sign-in page.

function LinkButton({ patientId, source }: { patientId: number; source: SourceState }) {
  const { client } = useSession();
  const [open, setOpen] = useState(false);
  const [consent, setConsent] = useState(false);
  const [error, setError] = useState("");

  const start = () =>
    client.link(patientId, source.name).then(
      ({ url }) => location.assign(url),
      (err: Error) => setError(err.message),
    );

  if (!open) {
    return <button onClick={() => setOpen(true)}>{source.current ? "Relink" : "Link"}</button>;
  }
  return (
    <div className="consent">
      <label>
        <input type="checkbox" checked={consent} onChange={(e) => setConsent(e.target.checked)} />
        I agree that this app will retrieve my {source.label} data on a schedule.
      </label>
      <button disabled={!consent} onClick={start}>
        Continue to {source.label}
      </button>
      <button className="link" onClick={() => setOpen(false)}>
        Cancel
      </button>
      {error && <p className="error">{error}</p>}
    </div>
  );
}

// Asks the patient to confirm, then removes the source and everything saved from it.

function UnlinkButton({
  patientId,
  source,
  onDone,
}: {
  patientId: number;
  source: SourceState;
  onDone: () => void;
}) {
  const { client } = useSession();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const close = () => {
    setOpen(false);
    setError("");
  };
  const unlink = () => {
    setBusy(true);
    setError("");
    client
      .unlink(patientId, source.name)
      .then(
        () => {
          close();
          onDone();
        },
        (err: Error) => setError(err.message),
      )
      .finally(() => setBusy(false));
  };

  if (!open) return <button onClick={() => setOpen(true)}>Unlink</button>;
  return (
    <div className="consent">
      <span>
        This permanently deletes all {source.label} data saved in this app
        {source.agent && " and disconnects your computer"}.
      </span>
      <button className="danger" disabled={busy} onClick={unlink}>
        {busy ? "Deleting…" : "Unlink and delete data"}
      </button>
      <button className="link" disabled={busy} onClick={close}>
        Cancel
      </button>
      {error && <p className="error">{error}</p>}
    </div>
  );
}

// Sends a file the patient exported from the source by hand, then reloads the chart.

function UploadButton({
  patientId,
  source,
  onDone,
}: {
  patientId: number;
  source: SourceState;
  onDone: () => void;
}) {
  const { client } = useSession();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const send = (file?: File) => {
    if (!file) return;
    setBusy(true);
    setError("");
    client
      .upload(patientId, source.name, file)
      .then(onDone, (err: Error) => setError(err.message))
      .finally(() => setBusy(false));
  };

  return (
    <>
      <label className="button" title={source.files.hint}>
        {busy ? "Uploading…" : "Upload export"}
        <input
          type="file"
          accept={source.files.accept}
          hidden
          disabled={busy}
          onChange={(e) => send(e.target.files?.[0])}
        />
      </label>
      {error && <p className="error">{error}</p>}
    </>
  );
}

// Every source at a glance. Opening the panel shows how to link, upload, or connect.

function SourcesPanel({ overlay, sources, onChange }: { overlay: Overlay; sources: SourceState[]; onChange: () => void }) {
  const isPatient = useSession().user.id === overlay.patient.id;
  const brief = sources.filter((s) => s.current || s.linkable);
  return (
    <details className="card sources-panel">
      <summary>
        {brief.map((s) => (
          <span key={s.name} className="source-brief">
            <strong>{s.label}</strong> <StatusChip link={s.current} />
            <small className="muted">through {formatDate(s.current?.dataThrough)}</small>
          </span>
        ))}
        <span className="manage">Manage</span>
      </summary>
      <ul className="sources">
        {sources.map((s) => (
          <li key={s.name}>
            <strong>{s.label}</strong>
            {s.files.hint && <small className="muted">{s.files.hint}</small>}
            {isPatient && s.linkable && <LinkButton patientId={overlay.patient.id} source={s} />}
            {s.files.accept && <UploadButton patientId={overlay.patient.id} source={s} onDone={onChange} />}
            {s.files.agent && <AgentPanel patientId={overlay.patient.id} source={s} onChange={onChange} />}
            {isPatient && s.current && (
              <UnlinkButton patientId={overlay.patient.id} source={s} onDone={onChange} />
            )}
          </li>
        ))}
      </ul>
    </details>
  );
}

export function PatientPage({ id }: { id: number }) {
  const { client } = useSession();
  const [days, setDays] = useState(DEFAULT_PERIOD);
  const [syncing, setSyncing] = useState(false);
  const [failure, setFailure] = useState("");
  const { from, to } = periodRange(new Date(), days);
  const { data, error, reload } = useLoad((c) => c.overlay(id, from, to), [id, from, to]);
  const insulins = useLoad((c) => c.insulins(), []).data ?? [];
  const sources = useSources();

  if (error) return <p className="error">{error}</p>;
  if (!data) return <p>Loading…</p>;

  const states = sourceStates(sources, data);
  const change = (work: Promise<unknown>) => {
    setFailure("");
    return work.then(reload, (err: Error) => setFailure(err.message));
  };
  const sync = () => {
    setSyncing(true);
    change(client.sync(id)).finally(() => setSyncing(false));
  };

  return (
    <>
      <header className="patient">
        <h1>{data.patient.name}</h1>
        <nav className="periods">
          {PERIODS.map((n) => (
            <button key={n} aria-pressed={n === days} onClick={() => setDays(n)}>
              {n} days
            </button>
          ))}
        </nav>
        <button onClick={sync} disabled={syncing}>
          {syncing ? "Syncing…" : "Sync now"}
        </button>
      </header>
      {failure && <p className="error">{failure}</p>}
      <SourcesPanel overlay={data} sources={states} onChange={reload} />
      <StatsPanel
        overlay={data}
        insulins={insulins}
        sandbox={states.some((s) => s.sandbox && s.current)}
        onPen={(name) => change(client.setPen(id, name))}
      />
      <h2>Day by day</h2>
      <section className="chart">
        {groupByDay(data).map((day) => (
          <DayChart
            key={day.date}
            day={day}
            insulins={insulins}
            onChoose={(dose, insulin) => change(client.chooseInsulin(id, dose, insulin))}
          />
        ))}
      </section>
    </>
  );
}
