import { StatusChip } from "../components/StatusChip";
import { formatDate } from "../chart/transform";
import { patientHref } from "../route";
import { sourceStates, useSources } from "../sources";
import { useLoad } from "../useLoad";

export function Patients() {
  const { data, error } = useLoad((c) => c.patients(), []);
  const sources = useSources();

  if (error) return <p className="error">{error}</p>;
  if (!data) return <p>Loading…</p>;

  // Only the sources someone uses get a column.

  const used = sources.filter((s) => data.some((p) => p.links.some((l) => l.source === s.name)));

  return (
    <table className="patients">
      <thead>
        <tr>
          <th>Patient</th>
          {used.map((s) => (
            <th key={s.name}>{s.label}</th>
          ))}
        </tr>
      </thead>
      <tbody>
        {data.map((summary) => (
          <tr key={summary.patient.id}>
            <td>
              <a href={patientHref(summary.patient.id)}>{summary.patient.name}</a>
            </td>
            {sourceStates(used, summary).map((s) => (
              <td key={s.name}>
                <StatusChip link={s.current} />
                <small>through {formatDate(s.current?.dataThrough)}</small>
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}
