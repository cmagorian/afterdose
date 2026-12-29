import { insulinName, Marker } from "../chart/marks";
import { InsulinOptions } from "./InsulinOptions";
import type { Change, Insulin, Overlay } from "../model";

const round = (n: number, places = 0): string => n.toFixed(places);

function Tile({ label, value, unit }: { label: string; value: string; unit?: string }) {
  return (
    <div className="card tile">
      <span className="tile-label">{label}</span>
      <span className="tile-value">
        {value}
        {unit && <small> {unit}</small>}
      </span>
    </div>
  );
}

function RangeTile({ glucose }: { glucose: Overlay["stats"]["glucose"] }) {
  const parts = [
    { name: "Below 70", percent: glucose.lowPercent, className: "range-low" },
    { name: "70–180", percent: glucose.inRangePercent, className: "range-in" },
    { name: "Above 180", percent: glucose.highPercent, className: "range-high" },
  ];
  return (
    <div className="card tile tile-wide">
      <span className="tile-label">Time in range</span>
      <div className="range">
        {parts.map((p) => (
          <span key={p.name} className={p.className} style={{ flexGrow: p.percent }} />
        ))}
      </div>
      <ul className="range-key">
        {parts.map((p) => (
          <li key={p.name}>
            <i className={p.className} />
            {p.name} <strong>{round(p.percent)}%</strong>
          </li>
        ))}
      </ul>
    </div>
  );
}

const signed = (n: number): string =>
  new Intl.NumberFormat("en", { maximumFractionDigits: 0, signDisplay: "exceptZero" }).format(n).replace("-", "−");

function ChangeCell({ change }: { change?: Change }) {
  return (
    <td className="number">
      {change?.doses ? (
        <>
          {signed(change.mgdl)} <small>n={change.doses}</small>
        </>
      ) : (
        <span className="muted">–</span>
      )}
    </td>
  );
}

const HOURS = [1, 2, 3, 4];
const GROUPS = [
  { key: "alone", label: "Dose alone" },
  { key: "mixed", label: "With carbs or another dose" },
] as const;

// The pen that needs this setting, InPen, takes rapid-acting cartridges only.

const PEN_ACTION = "Rapid Acting";

function PenPicker({
  pen,
  insulins,
  onPick,
}: {
  pen: string;
  insulins: Insulin[];
  onPick: (name: string) => void;
}) {
  return (
    <label className="pen">
      Pen holds
      <select value={pen} onChange={(e) => onPick(e.target.value)}>
        <option value="">not set</option>
        <InsulinOptions insulins={insulins} />
      </select>
    </label>
  );
}

// The numbers for the whole period. The glucose change after doses is left out
// while the glucose is made up.

export function StatsPanel({
  overlay,
  insulins,
  sandbox,
  onPen,
}: {
  overlay: Overlay;
  insulins: Insulin[];
  sandbox: boolean;
  onPen: (name: string) => void;
}) {
  const { stats, patient } = overlay;
  const withResponse = sandbox ? [] : stats.insulins.filter((i) => i.response.length > 0);
  const count = stats.insulins.reduce((n, i) => n + i.doses, 0);
  return (
    <section className="stats">
      {sandbox && (
        <p className="warning" role="note">
          The glucose below is sample data from Dexcom’s sandbox. It is not {patient.name}’s.
        </p>
      )}
      <div className="tiles">
        <Tile
          label={sandbox ? "Average glucose (sample)" : "Average glucose"}
          value={stats.glucose.readings ? round(stats.glucose.meanMgdl) : "–"}
          unit="mg/dL"
        />
        <RangeTile glucose={stats.glucose} />
        <Tile label="Doses" value={String(count)} unit={`over ${stats.doseDays} days`} />
      </div>
      <div className="card">
        <header className="card-head">
          <h2>Insulin</h2>
          <PenPicker pen={patient.penInsulin} insulins={insulins.filter((i) => i.action === PEN_ACTION)} onPick={onPen} />
        </header>
        <div className="scroll">
          <table className="data">
            <thead>
              <tr>
                <th>Insulin</th>
                <th className="number">Doses</th>
                <th className="number">Average dose</th>
                <th className="number">Per day</th>
              </tr>
            </thead>
            <tbody>
              {stats.insulins.map((i) => (
                <tr key={i.name + i.action}>
                  <td>
                    <svg className="swatch" viewBox="-7 -7 14 14" aria-hidden>
                      <Marker action={i.action} known={!!i.name} />
                    </svg>
                    {insulinName(i.name, i.action)}
                  </td>
                  <td className="number">{i.doses}</td>
                  <td className="number">{round(i.meanUnits, 1)} U</td>
                  <td className="number">{round(i.unitsPerDay, 1)} U</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p className="muted">Per day covers days with at least one logged dose. Units of different insulins are not equal.</p>
        {withResponse.length > 0 && (
          <>
            <h3>Average glucose change after a dose, mg/dL</h3>
            <div className="scroll">
              <table className="data">
                <thead>
                  <tr>
                    <th>Insulin</th>
                    <th />
                    {HOURS.map((h) => (
                      <th key={h} className="number">
                        {h} h
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {withResponse.flatMap((i) =>
                    GROUPS.map((g) => (
                      <tr key={i.name + i.action + g.key}>
                        <td>{g.key === "alone" && insulinName(i.name, i.action)}</td>
                        <td>{g.label}</td>
                        {HOURS.map((h) => (
                          <ChangeCell key={h} change={i.response.find((r) => r.hours === h)?.[g.key]} />
                        ))}
                      </tr>
                    )),
                  )}
                </tbody>
              </table>
            </div>
            <p className="muted">n is the number of doses behind each average.</p>
          </>
        )}
        {sandbox && (
          <p className="muted">Glucose change after each insulin appears once real glucose is linked.</p>
        )}
      </div>
    </section>
  );
}
