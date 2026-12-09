// How values read on the page.

export function duration(secs: number): string {
  if (!secs) return "–";
  const s = Math.round(secs);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  return s % 60 ? `${m}m ${s % 60}s` : `${m}m`;
}

export function ago(iso: string, now = Date.now()): string {
  const secs = Math.max(0, (now - new Date(iso).getTime()) / 1000);
  if (secs < 60) return "just now";
  const units: [number, string][] = [
    [86400 * 30, "mo"],
    [86400, "d"],
    [3600, "h"],
    [60, "m"],
  ];
  for (const [size, unit] of units) if (secs >= size) return `${Math.floor(secs / size)}${unit} ago`;
  return "just now";
}

export function when(iso: string): string {
  return new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

export function percent(rate: number): string {
  return `${Math.round(rate * 1000) / 10}%`;
}

export function shortDay(day: string): string {
  return new Date(day + "T00:00:00Z").toLocaleDateString(undefined, { month: "short", day: "numeric", timeZone: "UTC" });
}

// firstLine is a commit message's subject.
export function firstLine(msg: string): string {
  return msg.split("\n", 1)[0];
}
