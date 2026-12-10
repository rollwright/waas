// The WaaS UI's API: what internal/ui/server serves.

export type Status = "success" | "failure" | "cancelled";

export interface Delivery {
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
  last: Delivery;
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

// SignInNeeded is a read refused for want of a session.
export class SignInNeeded extends Error {}

async function get<T>(path: string): Promise<T> {
  const resp = await fetch(path, { headers: { Accept: "application/json" } });
  if (!resp.ok) {
    const body = await resp.json().catch(() => ({}));
    const message = body.error ?? `${resp.status} ${resp.statusText}`;
    throw resp.status === 401 && body.login ? new SignInNeeded(message) : new Error(message);
  }
  return resp.json();
}

export interface Provider {
  name: string;
  title: string;
}

// Me is who reads: login false when the UI signs nobody in, else the user,
// or the providers to sign in with.
export interface Me {
  login: boolean;
  user?: string;
  provider?: string;
  providers?: Provider[];
}

async function me(): Promise<Me> {
  const resp = await fetch("/api/me", { headers: { Accept: "application/json" } });
  const body = await resp.json().catch(() => ({}));
  if (resp.ok || (resp.status === 401 && body.login)) return body;
  throw new Error(body.error ?? `${resp.status} ${resp.statusText}`);
}

// signInURL starts signing in with a provider, coming back to this view.
export const signInURL = (p: Provider) =>
  "/auth/login/" + encodeURIComponent(p.name) + "?to=" + encodeURIComponent(location.pathname + location.search);

async function signOut() {
  await fetch("/auth/logout", { method: "POST" });
}

export const api = {
  // deliveries is a page of them: limit from the offset-th newest.
  deliveries: (f: Filters, offset: number, limit: number) =>
    get<Delivery[]>("/api/deliveries" + query({ ...f, offset: String(offset), limit: String(limit) })),
  summary: (f: Filters) => get<Summary>("/api/summary" + query({ ...f })),
  current: () => get<Delivery[]>("/api/current"),
  me,
  signOut,
};
