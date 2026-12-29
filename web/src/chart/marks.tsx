// How each kind of insulin is drawn. Shape and color show how it works, and the
// short code beside the units names the brand.

import type { Dose } from "../model";

interface Mark {
  d: string;
  className: string;
}

const CIRCLE = "M-5,0 A5,5 0 1,0 5,0 A5,5 0 1,0 -5,0 Z";
const TRIANGLE = "M-6,-5 L6,-5 L0,6 Z";
const DIAMOND = "M0,-7 L7,0 L0,7 L-7,0 Z";
const SQUARE = "M-5,-5 H5 V5 H-5 Z";

const MARKS: Record<string, Mark> = {
  Inhaled: { d: CIRCLE, className: "mark-inhaled" },
  "Rapid Acting": { d: TRIANGLE, className: "mark-rapid" },
  "Short Acting": { d: TRIANGLE, className: "mark-rapid" },
  "Intermediate Acting": { d: DIAMOND, className: "mark-long" },
  "Long Acting": { d: SQUARE, className: "mark-long" },
  Premixed: { d: DIAMOND, className: "mark-other" },
};

const OTHER: Mark = { d: CIRCLE, className: "mark-other" };

// A dose whose insulin is unknown is drawn hollow.

export function Marker({ action, known }: { action: string; known: boolean }) {
  const mark = MARKS[action] ?? OTHER;
  return <path className={`mark ${mark.className} ${known ? "" : "mark-unknown"}`} d={mark.d} />;
}

export const insulinName = (name: string, action: string): string => name || `${action || "Insulin"}, not identified`;

// How sure the app is about a dose's insulin.

export const SOURCE_LABEL: Record<string, string> = {
  choice: "picked by hand",
  source: "from the file",
  note: "from the note",
  pen: "assumed from the pen",
  "": "",
};

export const describeInsulin = (d: Dose): string =>
  d.insulin ? `${d.insulin} (${SOURCE_LABEL[d.insulinFrom]})` : insulinName("", d.kind);
