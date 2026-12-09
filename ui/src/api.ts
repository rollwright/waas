// The WaaS UI's API: what internal/ui/server serves.

export type Status = "success" | "failure" | "cancelled";

export interface Deployment {
  id: number;
  at: string;
  environment: string;
  service: string;
  service_type: string;
  status: Status;
  outcome?: string;
  duration_seconds: number;
  commit_hash: string;
  commit_author: string;
  commit_message: string;
  run_url: string;
  image_tag: string;
  run_id: string;
  triggered_by: string;
  written_by: string;
}

export interface Day {
  day: string;
  succeeded: number;
  failed: number;
  cancelled: number;
}

export interface ServiceSummary {
  environment: string;
  service: string;
  total: number;
  failed: number;
  avg_duration_seconds: number;
  last: Deployment;
}

export interface Summary {
  total: number;
  succeeded: number;
  failed: number;
  cancelled: number;
  success_rate: number;
  avg_duration_seconds: number;
  by_day: Day[];
  by_service: ServiceSummary[];
}

export interface Filters {
  environment: string;
  service: string;
  status: string;
  since: string;
}

function query(f: Record<string, string>): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(f)) if (v) q.set(k, v);
  const s = q.toString();
  return s ? "?" + s : "";
}

async function get<T>(path: string): Promise<T> {
  const resp = await fetch(path, { headers: { Accept: "application/json" } });
  if (!resp.ok) {
    const body = await resp.json().catch(() => ({}));
    throw new Error(body.error ?? `${resp.status} ${resp.statusText}`);
  }
  return resp.json();
}

export const api = {
  deployments: (f: Filters) => get<Deployment[]>("/api/deployments" + query({ ...f, limit: "200" })),
  summary: (f: Filters) => get<Summary>("/api/summary" + query({ ...f })),
  current: () => get<Deployment[]>("/api/current"),
};
