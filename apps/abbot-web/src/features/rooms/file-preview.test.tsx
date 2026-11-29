import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import {
  clampPreviewShare,
  FilePreviewPanel,
  MAX_PREVIEW_SHARE,
  PreviewProvider,
  previewKind,
  type Attachment,
} from "./file-preview";
import { MessageItem } from "./message-item";
import type { Message } from "./timeline";

const notes: Attachment = {
  id: "att1",
  document_id: "doc1",
  document_version_id: "ver1",
  filename: "notes.txt",
  media_type: "text/plain",
  size_bytes: 12,
  sha256: "0".repeat(64),
  available: true,
};

const message: Message = {
  id: "m1",
  tenant_id: "t1",
  room_id: "r1",
  author: { id: "h1", tenant_id: "t1", kind: "human", display_name: "Ada" },
  message_kind: "conversation",
  raw_message: "",
  segments: [],
  attachments: [notes],
  created_at: "2026-11-28T10:00:00Z",
} as Message;

afterEach(() => vi.unstubAllGlobals());

it("chooses a preview from the media type, name and size", () => {
  const file = { filename: "a.bin", size_bytes: 10 };
  expect(previewKind({ ...file, media_type: "image/png" })).toBe("image");
  expect(previewKind({ ...file, media_type: "application/pdf" })).toBe("pdf");
  expect(previewKind({ ...file, media_type: "text/html" })).toBe("html");
  expect(previewKind({ ...file, media_type: "application/json" })).toBe("text");
  expect(
    previewKind({
      filename: "main.go",
      media_type: "application/octet-stream",
      size_bytes: 10,
    }),
  ).toBe("text");
  expect(previewKind({ ...file, media_type: "application/zip" })).toBe("none");
  expect(
    previewKind({ ...file, media_type: "text/plain", size_bytes: 3e6 }),
  ).toBe("none");
});

function Room() {
  const [open, setOpen] = useState<Attachment>();
  return (
    <>
      <PreviewProvider onOpen={setOpen}>
        <MessageItem message={message} grouped={false} selfIds={new Set()} />
      </PreviewProvider>
      {open && (
        <FilePreviewPanel
          attachment={open}
          onClose={() => setOpen(undefined)}
        />
      )}
    </>
  );
}

it("opens a clicked file in the side panel and closes on Escape", async () => {
  const requested: string[] = [];
  vi.stubGlobal("fetch", async (url: string) => {
    requested.push(url);
    return new Response("hello, world", {
      headers: { "Content-Type": "text/plain" },
    });
  });
  // jsdom has no object URLs.
  URL.createObjectURL = () => "blob:preview";
  URL.revokeObjectURL = () => undefined;
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Room />
    </QueryClientProvider>,
  );

  fireEvent.click(screen.getByRole("link", { name: /notes\.txt/u }));

  const panel = await screen.findByRole("complementary", {
    name: /notes\.txt/u,
  });
  expect(await screen.findByText("hello, world")).toBeInTheDocument();
  expect(panel).toBeInTheDocument();
  expect(requested).toEqual(["/v0/document-versions/ver1/content"]);

  fireEvent.keyDown(window, { key: "Escape" });
  expect(screen.queryByRole("complementary")).not.toBeInTheDocument();
});

it("keeps the chat at least 38.2% wide and the panel at least 360px", () => {
  expect(clampPreviewShare(0.9, 2000)).toBe(MAX_PREVIEW_SHARE);
  expect(clampPreviewShare(0.4, 2000)).toBe(0.4);
  expect(clampPreviewShare(0.05, 2000)).toBe(360 / 2000);
});

it("resizes from the keyboard and remembers the width", () => {
  const stored = new Map<string, string>();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => stored.get(key) ?? null,
    setItem: (key: string, value: string) => stored.set(key, value),
  });
  vi.stubGlobal("fetch", () => new Promise(() => undefined));
  render(
    <QueryClientProvider client={new QueryClient()}>
      <div>
        <FilePreviewPanel attachment={notes} onClose={() => undefined} />
      </div>
    </QueryClientProvider>,
  );
  const handle = screen.getByRole("separator", { name: "Resize preview" });
  expect(handle).toHaveAttribute("aria-valuenow", "62");
  // Already at the cap: growing does nothing; shrinking narrows the panel.
  fireEvent.keyDown(handle, { key: "ArrowLeft" });
  expect(handle).toHaveAttribute("aria-valuenow", "62");
  // Quick presses in one tick all count.
  act(() => {
    fireEvent.keyDown(handle, { key: "ArrowRight" });
    fireEvent.keyDown(handle, { key: "ArrowRight" });
  });
  expect(handle).toHaveAttribute("aria-valuenow", "58");
  expect(Number(stored.get("abbot.previewShare"))).toBeCloseTo(0.578);
});
