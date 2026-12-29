import { insulinName, SOURCE_LABEL } from "../chart/marks";
import { clockOf } from "../chart/transform";
import { InsulinOptions } from "./InsulinOptions";
import type { Dose, Insulin } from "../model";

// One day's doses, each with its note and a way to set its insulin.

export function DoseTable({
  doses,
  insulins,
  onChoose,
}: {
  doses: Dose[];
  insulins: Insulin[];
  onChoose: (dose: Dose, insulin: string) => void;
}) {
  const unknown = doses.filter((d) => !d.insulin).length;
  if (doses.length === 0) return null;
  return (
    <details className="doses">
      <summary>
        {doses.length} {doses.length === 1 ? "dose" : "doses"}
        {unknown > 0 && `, ${unknown} not identified`}
      </summary>
      <div className="scroll">
        <table className="data">
          <thead>
            <tr>
              <th>Time</th>
              <th className="number">Units</th>
              <th>Note</th>
              <th>Insulin</th>
            </tr>
          </thead>
          <tbody>
            {doses.map((d, i) => (
              <tr key={i}>
                <td>{clockOf(d.t)}</td>
                <td className="number">{d.units}</td>
                <td>{d.note || <span className="muted">none</span>}</td>
                <td>
                  <select
                    aria-label={`Insulin at ${clockOf(d.t)}`}
                    value={d.insulinFrom === "choice" ? d.insulin : ""}
                    onChange={(e) => onChoose(d, e.target.value)}
                  >
                    <option value="">
                      {d.insulinFrom === "choice" ? "Clear this pick" : insulinName(d.insulin, d.kind)}
                    </option>
                    <InsulinOptions insulins={insulins} />
                  </select>{" "}
                  <small className="muted">{SOURCE_LABEL[d.insulinFrom]}</small>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </details>
  );
}
