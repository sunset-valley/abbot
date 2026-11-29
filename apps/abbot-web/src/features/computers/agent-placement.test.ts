import { runtimeConfig, settlePlacement } from "./agent-placement";
import type { LocalComputer } from "./queries";

const computers: LocalComputer[] = [
  {
    computer_id: "c1",
    display_name: "Mac",
    status: "online",
    upgrade_required: false,
    active_operations: 0,
    runtimes: [
      {
        type: "codex",
        status: "authentication_required",
        models: [{ id: "gpt", label: "GPT" }],
      },
      {
        type: "claude",
        status: "ready",
        models: [
          { id: "sonnet", label: "Sonnet" },
          {
            id: "opus",
            label: "Opus",
            is_default: true,
            allowed_reasoning_effort: ["low", "high"],
          },
        ],
      },
    ],
    workspace_grants: [
      { grant_id: "g-ro", label: "Docs", mode: "read-only" },
      { grant_id: "g-rw", label: "Work", mode: "workspace-write" },
    ],
  },
  {
    computer_id: "c2",
    display_name: "Linux box",
    status: "offline",
    upgrade_required: false,
    active_operations: 0,
    runtimes: [],
    workspace_grants: [],
  },
];

it("defaults to the first computer, a ready runtime, its default model and a writable grant", () => {
  expect(settlePlacement(computers, {})).toEqual({
    computerId: "c1",
    runtimeType: "claude",
    model: "opus",
    effort: "",
    grantId: "g-rw",
  });
});

it("keeps choices the parent still offers and drops ones it does not", () => {
  const settled = settlePlacement(computers, {
    computerId: "c1",
    runtimeType: "claude",
    model: "sonnet",
    effort: "high",
  });
  expect(settled.model).toBe("sonnet");
  expect(settled.effort).toBe("");
  expect(
    settlePlacement(computers, { model: "opus", effort: "high" }).effort,
  ).toBe("high");
});

it("keeps an existing agent's runtime even when it is not ready", () => {
  expect(
    settlePlacement(computers, { computerId: "c1", runtimeType: "codex" })
      .runtimeType,
  ).toBe("codex");
});

it("leaves fields empty when the computer offers nothing", () => {
  expect(settlePlacement(computers, { computerId: "c2" })).toEqual({
    computerId: "c2",
    runtimeType: "",
    model: "",
    effort: "",
    grantId: "",
  });
});

it("builds the runtime config TeamHub expects", () => {
  expect(
    runtimeConfig({
      computerId: "c1",
      runtimeType: "claude",
      model: "opus",
      effort: "",
      grantId: "g-rw",
    }),
  ).toEqual({
    model: "opus",
    placement: {
      type: "local",
      computer_id: "c1",
      runtime_type: "claude",
      workspace_grant_id: "g-rw",
    },
  });
});
