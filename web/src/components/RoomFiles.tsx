import {
  type DragEvent,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import { api, errorMessage, fileUrl, type RoomFile } from "../api";
import { subscribe } from "../events";
import { Icon } from "./Icon";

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

  const [confirming, setConfirming] = useState<string | null>(null);

  // Files dropped anywhere on the tab upload like the button does.
  const [dragging, setDragging] = useState(false);
  const hasFiles = (e: DragEvent) =>
    !busy && e.dataTransfer.types.includes("Files");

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

  // Deleting asks inline: some browsers (the desktop app's among them)
  // never show window.confirm and treat it as "cancel".
  async function remove(path: string) {
    setConfirming(null);
    try {
      await api.deleteFile(roomId, path);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    }
  }

  return (
    <section
      className={
        dragging ? "panel-section files dropping" : "panel-section files"
      }
      onDragOver={(e) => {
        if (!hasFiles(e)) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = "copy";
        setDragging(true);
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null))
          setDragging(false);
      }}
      onDrop={(e) => {
        setDragging(false);
        if (!hasFiles(e)) return;
        e.preventDefault();
        void upload(e.dataTransfer.files);
      }}
    >
      <div className="section-head">
        <h3>Room files</h3>
        <button
          className="small"
          onClick={() => input.current?.click()}
          disabled={busy}
        >
          <Icon name="upload" size={14} />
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
        <p className="row-sub" style={{ margin: 0 }}>
          No files yet. Agents save what they make here, or drop files to
          upload.
        </p>
      )}
      <ul className="file-list">
        {files.map((f) => (
          <li key={f.path}>
            <div className="file-row">
              <Icon name="file" />
              <button
                className="file-name"
                onClick={() => onOpen(f.path)}
                title={f.path}
              >
                <span>{f.path}</span>
              </button>
              <span className="meta">{size(f.size)}</span>
              <a
                className="icon-btn"
                href={fileUrl(roomId, f.path, true)}
                aria-label={`Download ${f.path}`}
                title="Download"
              >
                <Icon name="download" size={14} />
              </a>
              <button
                className="icon-btn"
                onClick={() => setConfirming(f.path)}
                aria-label={`Delete ${f.path}`}
                title="Delete"
                style={{ width: 28, height: 28 }}
              >
                <Icon name="trash" size={14} />
              </button>
            </div>
            {confirming === f.path && (
              <div className="file-confirm">
                <span>Delete this file? Its last version is kept.</span>
                <button
                  className="small destructive"
                  onClick={() => void remove(f.path)}
                >
                  Delete
                </button>
                <button
                  className="ghost small"
                  onClick={() => setConfirming(null)}
                >
                  Cancel
                </button>
              </div>
            )}
          </li>
        ))}
      </ul>
      {error && <p className="error small">{error}</p>}
      {dragging && <p className="drop-hint">Drop to upload</p>}
    </section>
  );
}
