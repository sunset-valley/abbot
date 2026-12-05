import { useEffect, useState } from "react";
import { api, errorMessage, type SearchResults } from "../api";
import { navigate } from "../router";

function excerpt(body: string, q: string) {
  const i = body.toLowerCase().indexOf(q.toLowerCase());
  const start = Math.max(0, i - 60);
  const text = body.slice(start, start + 220).replace(/\s+/g, " ");
  return (start > 0 ? "…" : "") + text + (start + 220 < body.length ? "…" : "");
}

export function SearchPage({ q }: { q: string }) {
  const [results, setResults] = useState<SearchResults | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let cancelled = false;
    setResults(null);
    api.search(q).then(
      (r) => !cancelled && setResults(r),
      (err: unknown) => !cancelled && setError(errorMessage(err)),
    );
    return () => {
      cancelled = true;
    };
  }, [q]);

  return (
    <div className="search-page scroll">
      <h1>Results for “{q}”</h1>
      {error && <p className="error">{error}</p>}
      {!results && !error && <p className="muted">Searching…</p>}
      {results && (
        <>
          <h3>Files</h3>
          {results.files.length === 0 && (
            <p className="muted small">No file names match.</p>
          )}
          <ul className="search-results">
            {results.files.map((f) => (
              <li key={f.room_id + f.path}>
                <a
                  href={`/rooms/${f.room_id}?file=${encodeURIComponent(f.path)}`}
                  onClick={(e) => {
                    e.preventDefault();
                    navigate(
                      `/rooms/${f.room_id}?file=${encodeURIComponent(f.path)}`,
                    );
                  }}
                >
                  {f.path}
                </a>{" "}
                <span className="muted small">in {f.room_name}</span>
              </li>
            ))}
          </ul>
          <h3>Messages</h3>
          {results.messages.length === 0 && (
            <p className="muted small">No messages match.</p>
          )}
          <ul className="search-results">
            {results.messages.map((m) => (
              <li key={m.id}>
                <a
                  href={`/rooms/${m.room_id}?m=${m.seq}`}
                  onClick={(e) => {
                    e.preventDefault();
                    navigate(`/rooms/${m.room_id}?m=${m.seq}`);
                  }}
                >
                  <strong>
                    {m.author_kind === "owner" ? "You" : m.author_name}
                  </strong>{" "}
                  <span className="muted small">
                    in {m.room_name} · {new Date(m.created_at).toLocaleString()}
                  </span>
                  <p className="small">{excerpt(m.body, q)}</p>
                </a>
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}
