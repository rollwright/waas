import { useCallback, useEffect, useState } from "react";
import { api, SignInNeeded, type Delivery, type Filters, type Summary } from "./api";
import { Current, Deliveries, Pager, Services, Stats, pageSize } from "./components";
import { DailyChart } from "./DailyChart";

const ranges = [
  ["24h", "24 hours"],
  ["7d", "7 days"],
  ["30d", "30 days"],
  ["90d", "90 days"],
  ["all", "All time"],
] as const;

// The filters live in the URL, so a view can be shared.
function readFilters(): Filters {
  const q = new URLSearchParams(location.search);
  return {
    environment: q.get("environment") ?? "",
    service: q.get("service") ?? "",
    status: q.get("status") ?? "",
    since: q.get("since") ?? "30d",
  };
}

// home is the view the brand links to: no filter, the default range.
const home: Filters = { environment: "", service: "", status: "", since: "30d" };

function writeFilters(f: Filters) {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(f)) if (v && !(k === "since" && v === "30d")) q.set(k, v);
  const s = q.toString();
  history.replaceState(null, "", s ? "?" + s : location.pathname);
}

// rangeStart is when a range begins, for the chart's first day.
function rangeStart(since: string): Date | null {
  const m = /^(\d+)([dh])$/.exec(since);
  if (!m) return null;
  const ms = Number(m[1]) * (m[2] === "d" ? 86400e3 : 3600e3);
  return new Date(Date.now() - ms + (m[2] === "d" ? 86400e3 : 0));
}

// App is the deliveries; user, when someone signed in, is shown with a way
// out, and onSignedOut is told when the session is gone.
export function App({ user, onSignedOut }: { user?: string; onSignedOut: () => void }) {
  const [filters, setFilters] = useState<Filters>(readFilters);
  const [summary, setSummary] = useState<Summary | null>(null);
  const [deliveries, setDeliveries] = useState<Delivery[]>([]);
  // page is the deliveries' page, from 1; a new filter starts it again.
  const [page, setPage] = useState(1);
  const [current, setCurrent] = useState<Delivery[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  const load = useCallback(async (f: Filters, page: number) => {
    setLoading(true);
    try {
      const size = pageSize.deliveries;
      const [s, d, c] = await Promise.all([api.summary(f), api.deliveries(f, (page - 1) * size, size), api.current()]);
      setSummary(s);
      setDeliveries(d);
      setCurrent(c);
      setError("");
    } catch (e) {
      if (e instanceof SignInNeeded) return onSignedOut();
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }, [onSignedOut]);

  useEffect(() => {
    writeFilters(filters);
    load(filters, page);
    const id = setInterval(() => load(filters, page), 30_000);
    return () => clearInterval(id);
  }, [filters, page, load]);

  const set = (patch: Partial<Filters>) => {
    setFilters((f) => ({ ...f, ...patch }));
    setPage(1);
  };
  // A table paged here starts again at its first page under new filters.
  const filterKey = JSON.stringify(filters);
  const environments = [...new Set(current.map((d) => d.environment).concat(summary?.by_service.map((s) => s.environment) ?? []))].sort();
  const services = [...new Set(current.map((d) => d.service).concat(summary?.by_service.map((s) => s.service) ?? []))].sort();
  const currentShown = current.filter(
    (d) => (!filters.environment || d.environment === filters.environment) && (!filters.service || d.service === filters.service),
  );

  return (
    <div className="page">
      <header className="top">
        <a
          className="brand"
          href="/"
          title="Home: every environment and service, the last 30 days"
          onClick={(e) => {
            e.preventDefault();
            setFilters(home);
            setPage(1);
          }}
        >
          <img src="/favicon.svg" alt="" height="28" />
          <span>WaaS</span>
          <span className="muted">deliveries</span>
        </a>
        <div className="filters">
          <select value={filters.environment} onChange={(e) => set({ environment: e.target.value })} aria-label="Environment">
            <option value="">All environments</option>
            {environments.map((e) => (
              <option key={e}>{e}</option>
            ))}
          </select>
          <select value={filters.service} onChange={(e) => set({ service: e.target.value })} aria-label="Service">
            <option value="">All services</option>
            {services.map((s) => (
              <option key={s}>{s}</option>
            ))}
          </select>
          <select value={filters.status} onChange={(e) => set({ status: e.target.value })} aria-label="Status">
            <option value="">Any status</option>
            <option value="success">Succeeded</option>
            <option value="failure">Failed</option>
            <option value="cancelled">Cancelled</option>
          </select>
          <div className="segmented" role="group" aria-label="Time range">
            {ranges.map(([v, label]) => (
              <button key={v} className={filters.since === v ? "on" : ""} onClick={() => set({ since: v })}>
                {label}
              </button>
            ))}
          </div>
          {(filters.environment || filters.service || filters.status) && (
            <button className="link" onClick={() => set({ environment: "", service: "", status: "" })}>
              Clear
            </button>
          )}
          {user && (
            <span className="user">
              <span className="muted">{user}</span>
              <button className="link" onClick={() => api.signOut().then(onSignedOut)}>
                Sign out
              </button>
            </span>
          )}
        </div>
      </header>

      {error && <div className="error">Couldn't load deliveries: {error}</div>}
      {loading && !summary && <p className="empty">Loading…</p>}

      {summary && (
        <main>
          <Stats s={summary} />
          <section className="card">
            <h2>Deliveries per day</h2>
            <DailyChart days={summary.by_day} from={rangeStart(filters.since)} />
          </section>
          <section className="card">
            <h2>Running now</h2>
            <p className="muted small">Each environment's latest successful delivery of each service.</p>
            <Current key={filterKey} rows={currentShown} onService={(service) => set({ service })} />
          </section>
          <section className="card">
            <h2>Services</h2>
            <Services key={filterKey} rows={summary.by_service} onService={(service) => set({ service })} />
          </section>
          <section className="card">
            <h2>Recent deliveries</h2>
            <Deliveries
              rows={deliveries}
              pager={<Pager page={page} size={pageSize.deliveries} total={summary.total} onPage={setPage} />}
              onService={(service) => set({ service })}
            />
          </section>
        </main>
      )}
    </div>
  );
}
