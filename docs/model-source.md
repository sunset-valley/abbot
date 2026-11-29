# Model Source

Each computer serves all of its agents from one source at a time. Setup asks
for it, and **Settings › Models** switches it later to BYOK; it does not offer
a switch to Subscription.

How agents, approvals and background work share a model is in
[Model scheduling](model-scheduling.md).

| Source       | Runtime                  | Where the model runs                                                                       |
| ------------ | ------------------------ | ------------------------------------------------------------------------------------------ |
| Subscription | Claude Code or Codex     | The plan the runtime is signed in to, with its own settings                                |
| BYOK         | Claude Code, Codex or Pi | Your own OpenAI-compatible or Anthropic endpoint, key and model, through the local gateway |

For BYOK you enter the base URL and key, and optionally a path and an
endpoint. Requests go to base URL + path + endpoint: the path defaults to
`/v1` and the endpoint to the runtime's own (`/messages` for Claude Code,
`/responses` for Codex, `/chat/completions` for Pi), and `-` leaves either one
out, so a provider under `/api/paas/v4` or a full request address pasted into
the base URL works too. The full address's ending sets the request format
(OpenAI Chat Completions, OpenAI Responses or Anthropic Messages); an address
that ends otherwise uses the runtime's own format. Nothing is probed: the refresh
button lists models at base URL + path + `/models`, with their names and
context windows, and **Test** sends one request to the full address. You type
the model ID when the endpoint lists none. BYOK needs a Computer at 0.56.0 or
later. The key stays on the computer in an owner-only file; the server never
stores or shows it. A switch moves every agent on the computer to the new
runtime and model. When an agent is still working, the switch asks first and
ends that work only if you confirm.

A Computer set up with the retired local model source still reports it until
its owner switches it to BYOK or Subscription. Until then its runtimes run on
their own sign-in and configuration, as on Subscription, so an agent on Pi
reaches a model only if Pi has one configured of its own.

## Web search

On Subscription, Claude Code and Codex keep their own web search, and agents
are told to use it first and `teamhub web search` and `teamhub web open` when it
fails. On BYOK the gateway cannot run that provider-hosted search, so the
computer turns it off and agents search and read pages only with
`teamhub web search` and `teamhub web open`, as Pi always does. A Claude Code
or Codex that reaches its model through an API endpoint set up in its own
configuration keeps its web tools, but agents are told to use the `teamhub web`
commands instead, since those tools may not work through that API. The
commands use the web search providers set up on the server (Tavily, Brave
Search, Firecrawl, Exa or You.com).
Without any key they search DuckDuckGo, which is free but blocks searches that
come too often; You.com also works without a key, with lower quality. Pages are
read from this computer by default. When a provider needs a key, a card in the
chat asks for it.

## Background Memory and Wiki

Memory facts and reports, Agent Memory, and personal Wiki generation use the
Runtime on the Computer where the relevant Agent is placed. On Pi, these calls
require a Computer Daemon at 0.55.0 or later and run on the same model as
Pi's own work: its default model, which is your own endpoint and key.
Background Pi calls run without tools or a saved Pi session. If Pi or its
model is unavailable, they wait or fail with a Runtime error; they never
switch to Codex or Claude Code.

A Codex or Claude Code placement can still use the other ready Runtime on
that Computer. These calls use the chosen Runtime's default endpoint; if
that endpoint is remote, it receives the input needed for the task.
