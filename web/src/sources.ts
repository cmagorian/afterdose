// The sources a patient can link or upload from, and how each link state reads on screen.
// The server owns the list; the client only pairs it with links.

import type { AgentKey, Link, PatientSummary, SourceInfo } from "./model";
import { useLoad } from "./useLoad";

export const useSources = (): SourceInfo[] => useLoad((c) => c.sources(), []).data ?? [];

export const labelOf = (sources: SourceInfo[], name: string): string =>
  sources.find((s) => s.name === name)?.label ?? name;

export interface SourceState extends SourceInfo {
  current?: Link;
  agent?: AgentKey;
}

// Every source paired with the patient's link and agent for it, if any.

export const sourceStates = (sources: SourceInfo[], summary: PatientSummary): SourceState[] =>
  sources.map((s) => ({
    ...s,
    current: summary.links.find((l) => l.source === s.name),
    agent: summary.agents.find((a) => a.source === s.name),
  }));

export const STATUS_LABEL: Record<string, string> = {
  linked: "linked",
  broken: "broken",
  pending: "pending",
  uploaded: "uploaded",
  none: "not linked",
};

export const statusOf = (link?: Link): string => link?.status ?? "none";
