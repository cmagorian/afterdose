import type { Insulin } from "../model";

// The choices of an insulin picker, grouped by how each insulin works.

export function InsulinOptions({ insulins }: { insulins: Insulin[] }) {
  const actions = [...new Set(insulins.map((i) => i.action))];
  return actions.map((action) => (
    <optgroup key={action} label={action}>
      {insulins
        .filter((i) => i.action === action)
        .map((i) => (
          <option key={i.name}>{i.name}</option>
        ))}
    </optgroup>
  ));
}
