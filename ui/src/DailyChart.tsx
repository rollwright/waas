import { useMemo, useState } from "react";
import type { Day } from "./api";
import { shortDay } from "./format";

// The segments, bottom up. Status colors, so each also has an icon and a
// label, and failures carry a hatch: red and green alone fail for
// red-green color blindness.
const segments = [
  { key: "succeeded", label: "Succeeded", icon: "✓", cls: "seg-success" },
  { key: "cancelled", label: "Cancelled", icon: "–", cls: "seg-cancelled" },
  { key: "failed", label: "Failed", icon: "✕", cls: "seg-failure" },
] as const;

const H = 180; // plot height
const PAD = { top: 8, right: 8, bottom: 22, left: 32 };
const GAP = 2; // surface gap between segments and bars

// fill is every day from the first (or from) to today, with the days that
// had no delivery at zero.
function fill(days: Day[], from: Date | null): Day[] {
  const by = new Map(days.map((d) => [d.day, d]));
  const first = from ?? (days.length ? new Date(days[0].day + "T00:00:00Z") : new Date());
  const out: Day[] = [];
  const today = new Date();
  for (let t = Date.UTC(first.getUTCFullYear(), first.getUTCMonth(), first.getUTCDate()); t <= today.getTime(); t += 86400e3) {
    const key = new Date(t).toISOString().slice(0, 10);
    out.push(by.get(key) ?? { day: key, succeeded: 0, failed: 0, cancelled: 0 });
  }
  return out;
}

function niceMax(v: number): number {
  if (v <= 4) return 4;
  const step = Math.pow(10, Math.floor(Math.log10(v)));
  for (const m of [1, 2, 2.5, 5, 10]) if (m * step >= v) return m * step;
  return v;
}

export function DailyChart({ days, from }: { days: Day[]; from: Date | null }) {
  const data = useMemo(() => fill(days, from), [days, from]);
  const [hover, setHover] = useState<number | null>(null);
  const [table, setTable] = useState(false);
  const [width, setWidth] = useState(800);
  const ref = (el: HTMLDivElement | null) => {
    if (el && Math.abs(el.clientWidth - width) > 4) setWidth(el.clientWidth);
  };

  const max = niceMax(Math.max(1, ...data.map((d) => d.succeeded + d.failed + d.cancelled)));
  const plotW = Math.max(100, width - PAD.left - PAD.right);
  const slot = plotW / Math.max(1, data.length);
  const barW = Math.max(2, Math.min(28, slot * 0.7));
  const y = (v: number) => (v / max) * H;
  const ticks = [0, max / 2, max];
  const labelEvery = Math.ceil(data.length / Math.max(1, Math.floor(plotW / 64)));

  const legend = (
    <div className="legend">
      {segments.map((s) => (
        <span key={s.key} className="legend-item">
          <svg width="12" height="12" aria-hidden="true">
            <rect width="12" height="12" rx="2" className={s.cls} />
            {s.key === "failed" && <rect width="12" height="12" rx="2" fill="url(#hatch)" />}
          </svg>
          <span aria-hidden="true">{s.icon}</span> {s.label}
        </span>
      ))}
      <button className="link toggle" onClick={() => setTable(!table)}>
        {table ? "Chart" : "Table"}
      </button>
    </div>
  );

  if (table) {
    return (
      <div>
        {legend}
        <div className="table-wrap short">
          <table>
            <thead>
              <tr>
                <th>Day</th>
                {segments.map((s) => (
                  <th key={s.key} className="num">
                    {s.label}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {[...data].reverse().map((d) => (
                <tr key={d.day}>
                  <td>{shortDay(d.day)}</td>
                  {segments.map((s) => (
                    <td key={s.key} className="num">
                      {d[s.key]}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    );
  }

  const h = hover !== null ? data[hover] : null;
  return (
    <div ref={ref} className="chart">
      {legend}
      <svg width={width} height={H + PAD.top + PAD.bottom} role="img" aria-label="Delivers per day by status">
        <defs>
          <pattern id="hatch" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
            <line x1="0" y1="0" x2="0" y2="5" className="hatch-line" strokeWidth="2" />
          </pattern>
        </defs>
        <g transform={`translate(${PAD.left},${PAD.top})`}>
          {ticks.map((t) => (
            <g key={t}>
              <line x1={0} x2={plotW} y1={H - y(t)} y2={H - y(t)} className="grid" />
              <text x={-6} y={H - y(t)} dy="0.32em" textAnchor="end" className="axis">
                {t}
              </text>
            </g>
          ))}
          {data.map((d, i) => {
            const x = i * slot + (slot - barW) / 2;
            let base = 0;
            const parts = segments.filter((s) => d[s.key] > 0);
            return (
              <g key={d.day}>
                {parts.map((s, j) => {
                  const v = d[s.key];
                  const top = j === parts.length - 1;
                  const segH = Math.max(1, y(v) - (j > 0 ? GAP : 0));
                  const yTop = H - y(base) - y(v);
                  base += v;
                  const r = top ? Math.min(4, barW / 2, segH) : 0;
                  const path =
                    `M${x},${yTop + segH} V${yTop + r} Q${x},${yTop} ${x + r},${yTop} ` +
                    `H${x + barW - r} Q${x + barW},${yTop} ${x + barW},${yTop + r} V${yTop + segH} Z`;
                  return (
                    <g key={s.key} opacity={hover === null || hover === i ? 1 : 0.45}>
                      <path d={path} className={s.cls} />
                      {s.key === "failed" && <path d={path} fill="url(#hatch)" />}
                    </g>
                  );
                })}
                {i % labelEvery === 0 && (
                  <text x={x + barW / 2} y={H + 15} textAnchor="middle" className="axis">
                    {shortDay(d.day)}
                  </text>
                )}
                <rect
                  x={i * slot}
                  y={0}
                  width={slot}
                  height={H}
                  fill="transparent"
                  onMouseEnter={() => setHover(i)}
                  onMouseLeave={() => setHover(null)}
                />
              </g>
            );
          })}
          <line x1={0} x2={plotW} y1={H} y2={H} className="baseline" />
        </g>
      </svg>
      {h && hover !== null && (
        <div
          className="tooltip"
          style={{
            left: Math.min(width - 170, Math.max(0, PAD.left + hover * slot + slot / 2 - 80)),
            top: 28,
          }}
        >
          <div className="tooltip-title">{shortDay(h.day)}</div>
          {[...segments].reverse().map((s) => (
            <div key={s.key} className="tooltip-row">
              <span>
                <span aria-hidden="true">{s.icon}</span> {s.label}
              </span>
              <strong>{h[s.key]}</strong>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
