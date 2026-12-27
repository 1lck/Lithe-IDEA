package agents

// The payloads and answers of the commands about running sessions, which package live answers.

// SessionRequest names a session; agents.cancel and agents.close take it.
type SessionRequest struct {
	Session string `json:"session"`
	// IdleMilliseconds has agents.close end the session only when nobody used it for as long.
	IdleMilliseconds *int64 `json:"idleMilliseconds,omitempty"`
}

// LiveSessions is agents.sessions' answer.
type LiveSessions struct {
	Sessions []LiveSession `json:"sessions"`
}

// Started is agents.start's answer.
type Started struct {
	Session string `json:"session"`
}

// TurnAnswer is the turn a command was about.
type TurnAnswer struct {
	Turn uint64 `json:"turn"`
}

// InputRequest is agents.prompt's payload. Mode is "" to open a turn, queue or steer.
type InputRequest struct {
	Session      string              `json:"session"`
	Text         string              `json:"text"`
	Attachments  []InputAttachment   `json:"attachments,omitempty"`
	References   []ComposerReference `json:"references,omitempty"`
	Mode         string              `json:"mode,omitempty"`
	ExpectedTurn uint64              `json:"expectedTurn,omitempty"`
	RetrySerial  uint64              `json:"retrySerial,omitempty"`
}

// QueueRequest is agents.updateQueue's payload; QueueUpdate says what may go together.
type QueueRequest struct {
	Session      string     `json:"session"`
	Remove       string     `json:"remove,omitempty"`
	Move         *QueueMove `json:"move,omitempty"`
	Steer        string     `json:"steer,omitempty"`
	ExpectedTurn uint64     `json:"expectedTurn,omitempty"`
	Resume       bool       `json:"resume"`
}

type QueueMove struct {
	Input string `json:"input"`
	To    int    `json:"to"`
}

// QuestionResponse is agents.respondQuestion's payload.
type QuestionResponse struct {
	Session   string           `json:"session"`
	Request   string           `json:"request"`
	Answers   []QuestionAnswer `json:"answers"`
	Cancelled bool             `json:"cancelled"`
}

// PermissionResponse is agents.respondPermission's payload.
type PermissionResponse struct {
	Session    string `json:"session"`
	Permission string `json:"permission"`
	Option     string `json:"option"`
}

// ConfigChange is agents.setConfigOption's payload.
type ConfigChange struct {
	Session string `json:"session"`
	Option  string `json:"option"`
	Value   string `json:"value"`
}

// WaitRequest is agents.waitEvents' payload. Without Sessions it takes the events of all.
type WaitRequest struct {
	After               uint64   `json:"after"`
	TimeoutMilliseconds int64    `json:"timeoutMilliseconds"`
	Limit               int      `json:"limit,omitempty"`
	Acknowledge         []uint64 `json:"acknowledge,omitempty"`
	Sessions            []string `json:"sessions,omitempty"`
}

// The operations of agents.projection, each with the answer it gives.
const (
	// ViewOpen makes a view for recorded messages; Started names it.
	ViewOpen = "open"
	// ViewRead answers a ViewUpdate since After.
	ViewRead = "read"
	// ViewPage adds Messages; PageShown answers.
	ViewPage = "page"
	// ViewClear takes the recorded messages out again, ViewRelease drops the view.
	ViewClear   = "clearHistory"
	ViewRelease = "release"
)

// ViewRequest is agents.projection's payload. A page or clear counts once for each Ticket, and only
// when that is higher than the last.
type ViewRequest struct {
	Op      string `json:"op"`
	Session string `json:"session,omitempty"`
	// Agent has to be readable for its messages to show; Cwd is where its relative paths start.
	Agent    string            `json:"agent,omitempty"`
	Cwd      string            `json:"cwd,omitempty"`
	After    uint64            `json:"after,omitempty"`
	Ticket   uint64            `json:"ticket,omitempty"`
	Messages []RecordedMessage `json:"messages,omitempty"`
	Start    uint64            `json:"start,omitempty"`
	End      uint64            `json:"end,omitempty"`
	Before   bool              `json:"before,omitempty"`
	Replace  bool              `json:"replace,omitempty"`
}

// PageShown says whether the view started over with the page, for want of room.
type PageShown struct {
	Restarted bool `json:"restarted"`
}

// PageRequest is agentSessions.page's payload: the messages before or after Cursor in the first Size
// bytes of a session file.
type PageRequest struct {
	Agent      string `json:"agent"`
	Path       string `json:"path"`
	Size       uint64 `json:"size"`
	Generation int64  `json:"generation"`
	Cursor     uint64 `json:"cursor"`
	Direction  string `json:"direction"`
	// Projection is the view that shows the page instead of the answer.
	Projection *PageTarget `json:"projection,omitempty"`
}

type PageTarget struct {
	Session string `json:"session"`
	Ticket  uint64 `json:"ticket"`
}
