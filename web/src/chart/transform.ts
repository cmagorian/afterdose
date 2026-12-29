// Pure data transforms for the chart. No React, so a native app can reuse them.
//
// Every time is wall clock in UTC form, so all reads use UTC getters and the
// browser's time zone never shifts a reading.

import type { Dose, Glucose, Overlay } from "../model";

export const TARGET_BAND = { low: 70, high: 180 };

const Y_RANGE = { min: 40, max: 400 };
const GRID_HOURS = 3;
const DAY_MS = 86_400_000;

// Readings further apart than this are drawn as separate line segments.

const GAP_MS = 15 * 60_000;

export interface Frame {
  width: number;
  height: number;
}

export interface Day {
  date: string;
  glucose: Glucose[];
  doses: Dose[];
}

const isoDate = (ms: number): string => new Date(ms).toISOString().slice(0, 10);

const minuteOf = (t: string): number => (Date.parse(t) % DAY_MS) / 60_000;

export const clockOf = (t: string): string => new Date(t).toISOString().slice(11, 16);

function byDate<T extends { t: string }>(rows: T[]): Map<string, T[]> {
  const groups = new Map<string, T[]>();
  for (const row of rows) {
    const date = isoDate(Date.parse(row.t));
    groups.set(date, [...(groups.get(date) ?? []), row]);
  }
  return groups;
}

// One Day per date in the overlay's span, newest first, with primes removed.

export function groupByDay(overlay: Overlay): Day[] {
  const glucose = byDate(overlay.glucose);
  const doses = byDate(overlay.doses.filter((d) => !d.prime));
  const days: Day[] = [];
  for (let ms = Date.parse(overlay.to) - DAY_MS; ms >= Date.parse(overlay.from); ms -= DAY_MS) {
    const date = isoDate(ms);
    days.push({ date, glucose: glucose.get(date) ?? [], doses: doses.get(date) ?? [] });
  }
  return days;
}

export const scaleX = (minute: number, frame: Frame): number => (minute / 1440) * frame.width;

export function scaleY(mgdl: number, frame: Frame): number {
  const clamped = Math.min(Y_RANGE.max, Math.max(Y_RANGE.min, mgdl));
  return frame.height * (1 - (clamped - Y_RANGE.min) / (Y_RANGE.max - Y_RANGE.min));
}

export const doseX = (d: Dose, frame: Frame): number => scaleX(minuteOf(d.t), frame);

const nearest = <T extends { t: string }>(rows: T[], minute: number, within: number): T | undefined =>
  rows
    .map((row) => ({ row, away: Math.abs(minuteOf(row.t) - minute) }))
    .filter(({ away }) => away <= within)
    .sort((a, b) => a.away - b.away)[0]?.row;

// What one day holds at one moment.

export interface Moment {
  minute: number;
  reading?: Glucose;
  doses: Dose[];
}

// How close the pointer must come to a dose to pick it, in minutes.

const DOSE_REACH = 12;

// Reads the day at a chart position. The moment settles on a nearby dose, then
// on the nearest reading, so what it shows is always a stored value.

export function momentAt(day: Day, x: number, frame: Frame): Moment {
  const pointer = Math.min(1439, Math.max(0, (x / frame.width) * 1440));
  const dose = nearest(day.doses, pointer, DOSE_REACH);
  const target = dose ? minuteOf(dose.t) : pointer;
  const reading = nearest(day.glucose, target, GAP_MS / 60_000);
  const minute = dose || !reading ? target : minuteOf(reading.t);
  const doses = dose ? day.doses.filter((d) => clockOf(d.t) === clockOf(dose.t)) : [];
  return { minute, reading, doses };
}

export const clockAt = (minute: number): string =>
  new Date(Math.floor(minute) * 60_000).toISOString().slice(11, 16);

// The label row of each dose. A label too close to the last one in its row moves
// up a row, and the least crowded row takes it when every row is full.

export function labelRows(doses: Dose[], frame: Frame, rows: number, width: number): number[] {
  const ends = Array<number>(rows).fill(-Infinity);
  return doses.map((d) => {
    const x = doseX(d, frame);
    const free = ends.findIndex((end) => x - end >= width);
    const row = free >= 0 ? free : ends.indexOf(Math.min(...ends));
    ends[row] = x;
    return row;
  });
}

// An SVG path through the readings, lifting the pen across gaps.

export function glucosePath(glucose: Glucose[], frame: Frame): string {
  const sorted = [...glucose].sort((a, b) => Date.parse(a.t) - Date.parse(b.t));
  return sorted
    .map((g, i) => {
      const gap = i === 0 || Date.parse(g.t) - Date.parse(sorted[i - 1].t) > GAP_MS;
      const x = scaleX(minuteOf(g.t), frame);
      const y = scaleY(g.mgdl, frame);
      return `${gap ? "M" : "L"}${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(" ");
}

export const gridHours = (): number[] =>
  Array.from({ length: 24 / GRID_HOURS + 1 }, (_, i) => i * GRID_HOURS);

// The server leaves unset times out, so a missing time reads as never.

const dateFormat =
  (options: Intl.DateTimeFormatOptions) =>
  (t?: string): string =>
    t ? new Date(t).toLocaleDateString(undefined, { timeZone: "UTC", ...options }) : "never";

export const formatDate = dateFormat({ dateStyle: "medium" });

export const formatDay = dateFormat({ weekday: "short", month: "short", day: "numeric" });

// The query range for the last `days` days ending today on the device clock, with `to` exclusive.

export function periodRange(now: Date, days: number): { from: string; to: string } {
  const end = Date.UTC(now.getFullYear(), now.getMonth(), now.getDate()) + DAY_MS;
  return { from: isoDate(end - days * DAY_MS), to: isoDate(end) };
}
