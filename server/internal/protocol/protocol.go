// Package protocol defines the JSON messages exchanged between the server
// and botd over the daemon WebSocket. Every frame is one Envelope.
//
// Compatibility: new fields must be optional, and both sides ignore message
// types they do not know, so a newer botd works with an older server and the
// reverse.
package protocol

import "encoding/json"

// Message types sent by botd.
const (
	TypeHello       = "hello"        // Hello
	TypeTurnSession = "turn.session" // TurnSession
	TypeTurnText    = "turn.text"    // TurnText
	TypeTurnTool    = "turn.tool"    // TurnTool
	TypeTurnDone    = "turn.done"    // TurnDone
	TypeTurnFailed  = "turn.failed"  // TurnFailed
	TypeBrowserDone = "browser.done" // BrowserDone
	TypeTokenSaved  = "token.saved"  // TokenSaved
)

// Message types sent by the server.
const (
	TypeTurnStart   = "turn.start"   // TurnStart
	TypeTurnCancel  = "turn.cancel"  // TurnCancel
	TypeBrowser     = "browser"      // Browser
	TypeToken       = "token"        // Token
	TypeRoomDeleted = "room.deleted" // RoomDeleted
)

// Browser actions.
const (
	BrowserOpen       = "open"       // show a window so the owner can sign in
	BrowserScreenshot = "screenshot" // capture the agent Chrome's most recently used web page
	BrowserStatus     = "status"     // whether the agent Chrome has a web page open (NoWindow if not)
)

// Failure codes in TurnFailed.Code.
const (
	CodeCancelled       = "cancelled"
	CodeProviderMissing = "provider_missing"
	CodeProviderError   = "provider_error"
	CodeBusy            = "busy"
)

// Envelope wraps every frame: Type selects how Data decodes.
type Envelope struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// Encode builds an envelope frame.
func Encode(typ string, data any) ([]byte, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return json.Marshal(Envelope{Type: typ, Data: raw})
}

// Hello is botd's first frame after connecting, and is resent whenever its
// provider status changes.
type Hello struct {
	Version   string           `json:"version"`
	Providers []ProviderStatus `json:"providers"`
}

// ProviderStatus describes one provider CLI on the computer.
type ProviderStatus struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
	LoggedIn  bool   `json:"logged_in"`
	// Browser reports whether this provider's agents get the browser tools.
	Browser bool `json:"browser"`
	// BrowserMissing says what this computer lacks for the browser tools.
	BrowserMissing string  `json:"browser_missing,omitempty"`
	Models         []Model `json:"models"`
	Error          string  `json:"error,omitempty"`
}

// Model is one model a provider offers.
type Model struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// TurnStart asks botd to run one agent turn.
// TurnRoutine describes a routine run.
type TurnRoutine struct {
	ID      string `json:"id"`
	Browser bool   `json:"browser,omitempty"`
}

type TurnStart struct {
	TurnID string `json:"turn_id"`
	// Kind is empty for a room turn, or KindWiki for a librarian job, which
	// works on the wiki instead of the room's files.
	Kind    string    `json:"kind,omitempty"`
	JobID   string    `json:"job_id,omitempty"`
	RoomID  string    `json:"room_id"`
	Agent   TurnAgent `json:"agent"`
	Session string    `json:"session,omitempty"` // provider session to resume
	Prompt  string    `json:"prompt"`
	// DM marks a direct message, which has no room memory.
	DM bool `json:"dm,omitempty"`
	// Mail marks a mail discussion: its context is the email's thread only,
	// so botd leaves out the shared wiki and the agent's own memory.
	Mail bool `json:"mail,omitempty"`
	// Tools says the turn gets the bot MCP server (room notes, tasks,
	// routines); its tools are listed and called through the server.
	Tools bool `json:"tools,omitempty"`
	// Routine marks a routine run: a fresh session with only the routine's
	// prompt, so botd leaves out the wiki, memory and room memory, and the
	// browser unless the routine asks for it.
	Routine *TurnRoutine `json:"routine,omitempty"`
}

// KindWiki marks a librarian turn.
const KindWiki = "wiki"

// TurnAgent is the agent configuration a turn needs.
type TurnAgent struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Model    string `json:"model,omitempty"`
	// Effort is the reasoning effort (low, medium, high, max), if the turn sets
	// one; empty leaves the CLI's default.
	Effort string `json:"effort,omitempty"`
}

// TurnCancel stops a running turn.
type TurnCancel struct {
	TurnID string `json:"turn_id"`
}

// RoomDeleted tells botd a room was deleted, so it removes its local copy
// of the room's files and memory.
type RoomDeleted struct {
	RoomID string `json:"room_id"`
}

// TurnSession reports the provider session ID as soon as it is known.
type TurnSession struct {
	TurnID  string `json:"turn_id"`
	Session string `json:"session"`
}

// TurnText streams reply text.
type TurnText struct {
	TurnID string `json:"turn_id"`
	Delta  string `json:"delta"`
}

// TurnTool reports tool activity; State is "start" or "done".
type TurnTool struct {
	TurnID string `json:"turn_id"`
	Name   string `json:"name"`
	State  string `json:"state"`
}

// TurnDone reports a successful turn. Text, when set, is the provider's final
// reply and replaces the streamed text. Files lists room files the turn
// created, changed or deleted, already uploaded to the server.
type TurnDone struct {
	TurnID  string `json:"turn_id"`
	Session string `json:"session,omitempty"`
	Text    string `json:"text,omitempty"`
	// Final is the part of Text written after the last tool call, when
	// Text also holds commentary from before it. Routine runs post only
	// this. Older botd versions leave it empty.
	Final string          `json:"final,omitempty"`
	Usage json.RawMessage `json:"usage,omitempty"`
	Files []string        `json:"files,omitempty"`
}

// TurnFailed reports a failed or cancelled turn.
type TurnFailed struct {
	TurnID  string `json:"turn_id"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Browser asks botd to act on the computer's agent browser. botd answers
// with a BrowserDone carrying the same RequestID.
type Browser struct {
	RequestID string `json:"request_id"`
	Action    string `json:"action"`
	AgentID   string `json:"agent_id,omitempty"`
}

// BrowserDone answers a Browser request. Image is a JPEG for screenshots.
type BrowserDone struct {
	RequestID string `json:"request_id"`
	Error     string `json:"error,omitempty"`
	NoWindow  bool   `json:"no_window,omitempty"`
	Image     []byte `json:"image,omitempty"`
}

// Token gives botd a new computer token. botd saves it and answers with a
// TokenSaved carrying the same RequestID; the server then retires the old
// token.
type Token struct {
	RequestID string `json:"request_id"`
	Token     string `json:"token"`
}

// TokenSaved confirms (or, with Error, refuses) a new token.
type TokenSaved struct {
	RequestID string `json:"request_id"`
	Error     string `json:"error,omitempty"`
}
