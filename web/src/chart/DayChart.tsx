import { type PointerEvent, useState } from "react";
import { DoseTable } from "../components/DoseTable";
import type { Dose, Glucose, Insulin } from "../model";
import { describeInsulin, Marker } from "./marks";
import {
  TARGET_BAND,
  type Day,
  type Frame,
  type Moment,
  clockAt,
  doseX,
  formatDay,
  glucosePath,
  gridHours,
  labelRows,
  momentAt,
  scaleX,
  scaleY,
} from "./transform";

const FRAME: Frame = { width: 960, height: 120 };
const LANE = 50;
const LABEL = { rows: 3, width: 40, height: 12 };
const MARGIN = { left: 34, right: 20, bottom: 18 };
const Y_TICKS = [70, 180, 300];

// Dexcom's trend names as arrows. Any other name shows no arrow.

const TRENDS: Record<string, string> = {
  doubleUp: "⇈",
  singleUp: "↑",
  fortyFiveUp: "↗",
  flat: "→",
  fortyFiveDown: "↘",
  singleDown: "↓",
  doubleDown: "⇊",
};

const glucoseLine = (g?: Glucose): string =>
  g ? `${g.mgdl} mg/dL ${TRENDS[g.trend] ?? ""}`.trim() : "No reading";

const NOTE_LENGTH = 38;

const shorten = (note: string): string =>
  note.length > NOTE_LENGTH ? `${note.slice(0, NOTE_LENGTH - 1)}…` : note;

const doseLines = (d: Dose): string[] => [
  `${d.units} U ${describeInsulin(d)}`,
  ...(d.note ? [`Note: ${shorten(d.note)}`] : []),
  ...(d.carbsG ? [`Carbs ${d.carbsG} g`] : []),
  ...(d.recommendedUnits ? [`Recommended ${d.recommendedUnits} U`] : []),
];

// The bar at the pointer, with the glucose and doses at that moment beside it.

function Readout({ moment }: { moment: Moment }) {
  const width = 250;
  const x = scaleX(moment.minute, FRAME);
  const left = x + 10 + width > FRAME.width ? x - 10 - width : x + 10;
  const lines = moment.doses.flatMap(doseLines);
  return (
    <g className="readout" pointerEvents="none">
      <line className="cursor" x1={x} x2={x} y1={-LANE} y2={FRAME.height} />
      {moment.reading && (
        <circle className="cursor-dot" cx={x} cy={scaleY(moment.reading.mgdl, FRAME)} r={4} />
      )}
      <g transform={`translate(${left}, 4)`}>
        <rect width={width} height={26 + lines.length * 15} rx={4} />
        <text className="now" x={8} y={17}>
          {clockAt(moment.minute)} · {glucoseLine(moment.reading)}
        </text>
        {lines.map((line, i) => (
          <text key={i} x={8} y={33 + i * 15}>
            {line}
          </text>
        ))}
      </g>
    </g>
  );
}

export function DayChart({
  day,
  insulins,
  onChoose,
}: {
  day: Day;
  insulins: Insulin[];
  onChoose: (dose: Dose, insulin: string) => void;
}) {
  const insulinOf = (d: Dose) => insulins.find((i) => i.name === d.insulin);
  const [moment, setMoment] = useState<Moment | null>(null);
  const { width, height } = FRAME;
  const rows = labelRows(day.doses, FRAME, LABEL.rows, LABEL.width);
  const viewBox = [
    -MARGIN.left,
    -LANE,
    width + MARGIN.left + MARGIN.right,
    height + LANE + MARGIN.bottom,
  ].join(" ");

  const scrub = (e: PointerEvent<SVGSVGElement>) => {
    const toChart = e.currentTarget.getScreenCTM()?.inverse();
    if (toChart) setMoment(momentAt(day, new DOMPoint(e.clientX, e.clientY).matrixTransform(toChart).x, FRAME));
  };

  return (
    <figure className="card day">
      <figcaption>{formatDay(day.date)}</figcaption>
      <svg
        viewBox={viewBox}
        role="img"
        aria-label={`Glucose and doses on ${day.date}`}
        onPointerDown={scrub}
        onPointerMove={scrub}
        onPointerLeave={() => setMoment(null)}
      >
        <rect
          className="band"
          x={0}
          width={width}
          y={scaleY(TARGET_BAND.high, FRAME)}
          height={scaleY(TARGET_BAND.low, FRAME) - scaleY(TARGET_BAND.high, FRAME)}
        />
        <rect className="frame" width={width} height={height} />
        {gridHours().map((h) => (
          <g key={h} transform={`translate(${scaleX(h * 60, FRAME)}, 0)`}>
            <line className="grid" y2={height} />
            <text className="axis" y={height + 14} textAnchor="middle">
              {String(h).padStart(2, "0")}:00
            </text>
          </g>
        ))}
        {Y_TICKS.map((v) => (
          <text key={v} className="axis" x={-6} y={scaleY(v, FRAME) + 4} textAnchor="end">
            {v}
          </text>
        ))}
        <path className="glucose" d={glucosePath(day.glucose, FRAME)} />
        {day.doses.map((d, i) => (
          <g key={i} transform={`translate(${doseX(d, FRAME)}, 0)`}>
            <line className="dose-line" y2={height} />
            <g transform="translate(0, -8)">
              <Marker action={insulinOf(d)?.action ?? d.kind} known={!!d.insulin} />
            </g>
            <text className="dose-units" y={-16 - rows[i] * LABEL.height} textAnchor="middle">
              {d.units} {insulinOf(d)?.code}
            </text>
          </g>
        ))}
        {moment && <Readout moment={moment} />}
      </svg>
      <DoseTable doses={day.doses} insulins={insulins} onChoose={onChoose} />
    </figure>
  );
}
