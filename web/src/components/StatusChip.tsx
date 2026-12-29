import type { Link } from "../model";
import { STATUS_LABEL, statusOf } from "../sources";

export function StatusChip({ link }: { link?: Link }) {
  const status = statusOf(link);
  return (
    <span className={`chip chip-${status}`} title={link?.error || undefined}>
      {STATUS_LABEL[status] ?? status}
      {link?.error && `: ${link.error}`}
    </span>
  );
}
