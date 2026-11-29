import { useQuery } from "@tanstack/react-query";
import { Download, FileText, X } from "lucide-react";
import {
  createContext,
  useContext,
  useEffect,
  useState,
  type ReactNode,
} from "react";
import { Spinner } from "@/components/ui/spinner";
import { t } from "@/i18n";
import type { Schemas } from "@/lib/api";
import { formatBytes } from "./format";

export type Attachment = Schemas["MessageAttachment"];

/** Larger files are offered as a download instead of loaded into the page. */
const MAX_PREVIEW_BYTES = 50 * 1024 * 1024;
const MAX_TEXT_BYTES = 2 * 1024 * 1024;

const TEXT_EXTENSIONS =
  /\.(txt|md|markdown|csv|tsv|log|json|ya?ml|toml|xml|ini|sh|py|js|jsx|ts|tsx|go|rs|java|c|h|cpp|css|sql)$/iu;

export type PreviewKind =
  | "image"
  | "video"
  | "audio"
  | "pdf"
  | "html"
  | "text"
  | "none";

/** How a file can be shown in the page, from its media type and name. */
export function previewKind(
  attachment: Pick<Attachment, "media_type" | "filename" | "size_bytes">,
): PreviewKind {
  const type = attachment.media_type.toLowerCase();
  if (attachment.size_bytes > MAX_PREVIEW_BYTES) return "none";
  if (type.startsWith("image/")) return "image";
  if (type.startsWith("video/")) return "video";
  if (type.startsWith("audio/")) return "audio";
  if (type === "application/pdf") return "pdf";
  if (type === "text/html") return "html";
  const textual =
    type.startsWith("text/") ||
    type === "application/json" ||
    type.endsWith("+json") ||
    type.endsWith("+xml") ||
    TEXT_EXTENSIONS.test(attachment.filename);
  if (textual && attachment.size_bytes <= MAX_TEXT_BYTES) return "text";
  return "none";
}

export function contentUrl(
  attachment: Pick<Attachment, "document_version_id">,
) {
  return `/v0/document-versions/${encodeURIComponent(attachment.document_version_id)}/content`;
}

const PreviewContext = createContext<
  ((attachment: Attachment) => void) | undefined
>(undefined);

/** Opens a file in the Room's side panel; undefined outside a Room. */
export function useOpenPreview() {
  return useContext(PreviewContext);
}

export function PreviewProvider({
  onOpen,
  children,
}: {
  onOpen: (attachment: Attachment) => void;
  children: ReactNode;
}) {
  return (
    <PreviewContext.Provider value={onOpen}>{children}</PreviewContext.Provider>
  );
}

/**
 * The server serves every file as a sandboxed download, so the panel reads
 * the bytes itself and renders them locally.
 */
function useBlobUrl(attachment: Attachment, enabled: boolean) {
  const blob = useQuery({
    queryKey: ["file-preview", attachment.document_version_id],
    enabled,
    staleTime: Number.POSITIVE_INFINITY,
    gcTime: 60_000,
    queryFn: async ({ signal }) => {
      const response = await globalThis.fetch(contentUrl(attachment), {
        credentials: "include",
        signal,
      });
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const bytes = await response.blob();
      // Keep the declared type: the response says octet-stream semantics.
      return new Blob([bytes], { type: attachment.media_type });
    },
  });
  const [url, setUrl] = useState<string>();
  useEffect(() => {
    if (!blob.data) return;
    const next = URL.createObjectURL(blob.data);
    setUrl(next);
    return () => URL.revokeObjectURL(next);
  }, [blob.data]);
  return { url, blob: blob.data, isError: blob.isError };
}

function useText(blob: Blob | undefined) {
  const [text, setText] = useState<string>();
  useEffect(() => {
    let live = true;
    void blob?.text().then((value) => live && setText(value));
    return () => {
      live = false;
    };
  }, [blob]);
  return text;
}

function PreviewBody({ attachment }: { attachment: Attachment }) {
  const kind = previewKind(attachment);
  const { url, blob, isError } = useBlobUrl(attachment, kind !== "none");
  const text = useText(kind === "text" || kind === "html" ? blob : undefined);

  if (kind === "none")
    return (
      <div className="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center text-muted">
        <FileText className="size-10 text-faint" />
        <p>{t("preview.unsupported")}</p>
      </div>
    );
  if (isError)
    return <p className="p-8 text-center text-danger">{t("preview.failed")}</p>;
  const loading =
    !url || ((kind === "text" || kind === "html") && text === undefined);
  if (loading)
    return (
      <div className="grid flex-1 place-items-center text-faint">
        <Spinner />
      </div>
    );

  switch (kind) {
    case "image":
      return (
        <div className="grid flex-1 place-items-center overflow-auto bg-sunken p-4">
          <img
            src={url}
            alt={attachment.filename}
            className="max-h-full max-w-full object-contain"
          />
        </div>
      );
    case "video":
      return (
        <div className="grid flex-1 place-items-center bg-black">
          {/* Shared files carry no caption track to attach. */}
          {/* eslint-disable-next-line jsx-a11y/media-has-caption */}
          <video src={url} controls className="max-h-full max-w-full" />
        </div>
      );
    case "audio":
      return (
        <div className="grid flex-1 place-items-center p-8">
          {/* Shared files carry no caption track to attach. */}
          {/* eslint-disable-next-line jsx-a11y/media-has-caption */}
          <audio src={url} controls className="w-full" />
        </div>
      );
    case "pdf":
      return (
        <iframe
          src={url}
          title={attachment.filename}
          className="flex-1 border-0 bg-white"
        />
      );
    case "html":
      // Opaque origin: scripts may run but cannot reach this app or its cookies.
      return (
        <iframe
          srcDoc={text}
          sandbox="allow-scripts"
          title={attachment.filename}
          className="flex-1 border-0 bg-white"
        />
      );
    default:
      return (
        <pre className="flex-1 overflow-auto p-4 font-mono text-[12.5px] leading-relaxed break-words whitespace-pre-wrap">
          {text}
        </pre>
      );
  }
}

/** Right-hand panel beside the timeline. */
export function FilePreviewPanel({
  attachment,
  onClose,
}: {
  attachment: Attachment;
  onClose: () => void;
}) {
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  return (
    <aside
      aria-label={t("preview.label", { name: attachment.filename })}
      className="flex w-[61.8%] min-w-[360px] shrink-0 flex-col border-l border-line bg-surface"
    >
      <header className="flex h-14 shrink-0 items-center gap-2 border-b border-line px-4">
        <div className="min-w-0 flex-1">
          <div className="truncate text-[13.5px] font-semibold">
            {attachment.filename}
          </div>
          <div className="text-[11.5px] text-faint">
            {formatBytes(attachment.size_bytes)} · {attachment.media_type}
          </div>
        </div>
        <a
          href={contentUrl(attachment)}
          download={attachment.filename}
          title={t("preview.download")}
          aria-label={t("preview.download")}
          className="grid size-8 place-items-center rounded-md text-muted hover:bg-hover hover:text-ink"
        >
          <Download className="size-4" />
        </a>
        <button
          type="button"
          onClick={onClose}
          title={t("preview.close")}
          aria-label={t("preview.close")}
          className="grid size-8 place-items-center rounded-md text-muted hover:bg-hover hover:text-ink"
        >
          <X className="size-4" />
        </button>
      </header>
      <div className="flex min-h-0 flex-1 flex-col">
        <PreviewBody key={attachment.id} attachment={attachment} />
      </div>
    </aside>
  );
}
