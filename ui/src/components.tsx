import { useState, type ReactNode } from "react";
import type { Delivery, ServiceSummary, Status, Summary } from "./api";
import { ago, duration, firstLine, percent, when } from "./format";

const statusLabel: Record<Status, string> = { success: "Succeeded", failure: "Failed", cancelled: "Cancelled" };
const statusIcon: Record<Status, string> = { success: "✓", failure: "✕", cancelled: "–" };

// StatusBadge is a status as icon and word, never color alone.
export function StatusBadge({ status }: { status: Status }) {
  return (
    <span className={`badge badge-${status}`}>
      <span aria-hidden="true">{statusIcon[status] ?? "?"}</span> {statusLabel[status] ?? status}
    </span>
  );
}

export function Stats({ s }: { s: Summary }) {
  const tiles: [string, string, string?][] = [
    ["Deliveries", String(s.total)],
    ["Success rate", s.succeeded + s.failed ? percent(s.success_rate) : "–", `${s.failed} failed`],
    ["Average delivery", duration(s.avg_duration_seconds), "successful deliveries"],
    ["Services", String(new Set(s.by_service.map((x) => x.service)).size)],
  ];
  return (
    <div className="stats">
      {tiles.map(([label, value, note]) => (
        <div className="stat" key={label}>
          <div className="stat-label">{label}</div>
          <div className="stat-value">{value}</div>
          {note && <div className="stat-note">{note}</div>}
        </div>
      ))}
    </div>
  );
}

function Commit({ d }: { d: Delivery }) {
  return (
    <span className="commit" title={d.commit_message}>
      <code>{d.commit_hash || "–"}</code> {firstLine(d.commit_message)}
    </span>
  );
}

function Run({ d }: { d: Delivery }) {
  return d.run_url ? (
    <a href={d.run_url} target="_blank" rel="noreferrer">
      run {d.run_id}
    </a>
  ) : (
    <span className="muted">–</span>
  );
}

// Pager moves through total rows, size to a page; it shows nothing when they
// fit on one.
export function Pager({ page, size, total, onPage }: { page: number; size: number; total: number; onPage: (p: number) => void }) {
  if (total <= size) return null;
  const pages = Math.ceil(total / size);
  return (
    <nav className="pager" aria-label="Pages">
      <span className="muted small">
        {(page - 1) * size + 1}–{Math.min(page * size, total)} of {total}
      </span>
      <button className="link" disabled={page <= 1} onClick={() => onPage(page - 1)}>
        ‹ Previous
      </button>
      <span className="muted small">
        Page {page} of {pages}
      </span>
      <button className="link" disabled={page >= pages} onClick={() => onPage(page + 1)}>
        Next ›
      </button>
    </nav>
  );
}

// usePaged is rows a page at a time, paged here, and the Pager for them. A
// page past the end, when rows shrink, is the last one.
function usePaged<T>(rows: T[], size: number): [T[], ReactNode] {
  const [page, setPage] = useState(1);
  const shown = Math.min(page, Math.max(1, Math.ceil(rows.length / size)));
  return [rows.slice((shown - 1) * size, shown * size), <Pager page={shown} size={size} total={rows.length} onPage={setPage} />];
}

// pageSize is how many rows a table shows at once.
export const pageSize = { current: 10, services: 10, deliveries: 20 };

// Current is what each environment runs: one column per environment, a row
// per service.
export function Current({ rows, onService }: { rows: Delivery[]; onService: (s: string) => void }) {
  const [services, pager] = usePaged([...new Set(rows.map((r) => r.service))].sort(), pageSize.current);
  if (!rows.length) return <p className="empty">Nothing delivered yet.</p>;
  const envs = [...new Set(rows.map((r) => r.environment))].sort();
  const at = new Map(rows.map((r) => [r.environment + "\u0000" + r.service, r]));
  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Service</th>
            {envs.map((e) => (
              <th key={e}>{e}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {services.map((s) => (
            <tr key={s}>
              <td>
                <button className="link" onClick={() => onService(s)}>
                  {s}
                </button>
              </td>
              {envs.map((e) => {
                const d = at.get(e + "\u0000" + s);
                return (
                  <td key={e}>
                    {d ? (
                      <>
                        <code>{d.image_tag || d.commit_hash}</code>
                        <div className="muted small" title={when(d.at)}>
                          {ago(d.at)}
                        </div>
                      </>
                    ) : (
                      <span className="muted">–</span>
                    )}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
      {pager}
    </div>
  );
}

export function Services({ rows, onService }: { rows: ServiceSummary[]; onService: (s: string) => void }) {
  const [page, pager] = usePaged(rows, pageSize.services);
  if (!rows.length) return <p className="empty">No deliveries in this range.</p>;
  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Service</th>
            <th>Environment</th>
            <th className="num">Deliveries</th>
            <th className="num">Failed</th>
            <th className="num">Average</th>
            <th>Last</th>
          </tr>
        </thead>
        <tbody>
          {page.map((r) => (
            <tr key={r.environment + "/" + r.service}>
              <td>
                <button className="link" onClick={() => onService(r.service)}>
                  {r.service}
                </button>
              </td>
              <td>{r.environment}</td>
              <td className="num">{r.total}</td>
              <td className="num">{r.failed || <span className="muted">0</span>}</td>
              <td className="num">{duration(r.avg_duration_seconds)}</td>
              <td>
                <StatusBadge status={r.last.status} />{" "}
                <span className="muted small" title={when(r.last.at)}>
                  {ago(r.last.at)}
                </span>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {pager}
    </div>
  );
}

// Deliveries is a page of deliveries, paged by the API: pager moves through
// them.
export function Deliveries({ rows, pager, onService }: { rows: Delivery[]; pager: ReactNode; onService: (s: string) => void }) {
  if (!rows.length) return <p className="empty">No deliveries in this range.</p>;
  return (
    <div className="table-wrap">
      <table>
        <thead>
          <tr>
            <th>When</th>
            <th>Service</th>
            <th>Environment</th>
            <th>Status</th>
            <th>Image</th>
            <th>Commit</th>
            <th className="num">Took</th>
            <th>By</th>
            <th>Run</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((d) => (
            <tr key={d.id}>
              <td title={when(d.at)}>{ago(d.at)}</td>
              <td>
                <button className="link" onClick={() => onService(d.service)}>
                  {d.service}
                </button>
              </td>
              <td>{d.environment}</td>
              <td>
                <StatusBadge status={d.status} />
                {d.outcome && <div className="muted small">{d.outcome}</div>}
              </td>
              <td>
                <code>{d.image_tag || "–"}</code>
              </td>
              <td className="wide">
                <Commit d={d} />
              </td>
              <td className="num">{duration(d.duration_seconds)}</td>
              <td title={d.written_by ? "recorded by " + d.written_by : undefined}>{d.triggered_by || "–"}</td>
              <td>
                <Run d={d} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {pager}
    </div>
  );
}
