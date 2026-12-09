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

// Current is what each environment runs: one column per environment.
export function Current({ rows, onService }: { rows: Delivery[]; onService: (s: string) => void }) {
  if (!rows.length) return <p className="empty">Nothing delivered yet.</p>;
  const envs = [...new Set(rows.map((r) => r.environment))].sort();
  const services = [...new Set(rows.map((r) => r.service))].sort();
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
    </div>
  );
}

export function Services({ rows, onService }: { rows: ServiceSummary[]; onService: (s: string) => void }) {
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
          {rows.map((r) => (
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
    </div>
  );
}

export function Deliveries({ rows, onService }: { rows: Delivery[]; onService: (s: string) => void }) {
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
    </div>
  );
}
