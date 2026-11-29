import { useCallback, useEffect, useRef, useState } from "react";
import { api, errorMessage, fileUrl, type RoomFile } from "../api";
import { subscribe } from "../events";

function size(n: number) {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

export function RoomFiles({
  roomId,
  onOpen,
}: {
  roomId: string;
  onOpen: (path: string) => void;
}) {
  const [files, setFiles] = useState<RoomFile[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  const load = useCallback(async () => {
    try {
      setFiles(await api.files(roomId));
    } catch (err) {
      setError(errorMessage(err));
    }
  }, [roomId]);

  useEffect(() => {
    void load();
    return subscribe((e) => {
      if (e.type === "ready") void load();
      if (e.type === "files.changed" && e.data.room_id === roomId) void load();
    });
  }, [roomId, load]);

  async function upload(list: FileList | null) {
    if (!list?.length) return;
    setBusy(true);
    setError("");
    try {
      for (const f of Array.from(list)) {
        await api.uploadFile(roomId, f.name, f);
      }
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
      if (input.current) input.current.value = "";
    }
  }

  async function remove(path: string) {
    if (
      !window.confirm(`Delete ${path}? The last version is kept on the server.`)
    )
      return;
    try {
      await api.deleteFile(roomId, path);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <section className="files">
      <div className="section-head">
        <h3>Files</h3>
        <button
          className="link small"
          onClick={() => input.current?.click()}
          disabled={busy}
        >
          {busy ? "Uploading…" : "Upload"}
        </button>
        <input
          ref={input}
          type="file"
          multiple
          hidden
          onChange={(e) => void upload(e.target.files)}
        />
      </div>
      {files.length === 0 && (
        <p className="muted small">
          No files yet. Agents save what they make here.
        </p>
      )}
      <ul className="file-list">
        {files.map((f) => (
          <li key={f.path}>
            <button
              className="link file-name"
              onClick={() => onOpen(f.path)}
              title={f.path}
            >
              {f.path}
            </button>
            <span className="muted small">{size(f.size)}</span>
            <a
              className="small"
              href={fileUrl(roomId, f.path, true)}
              aria-label={`Download ${f.path}`}
            >
              ↓
            </a>
            <button
              className="link small danger"
              onClick={() => void remove(f.path)}
              aria-label={`Delete ${f.path}`}
            >
              ×
            </button>
          </li>
        ))}
      </ul>
      {error && <p className="error small">{error}</p>}
    </section>
  );
}
