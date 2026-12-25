import type { Service } from "../lib/types/projects";

export function groupByProject(services: Service[]): Record<number, Service[]> {
  const out: Record<number, Service[]> = {};
  for (const s of services) (out[s.projectId] ??= []).push(s);
  return out;
}
