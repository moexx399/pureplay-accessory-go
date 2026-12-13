package accessory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
)

// ConnState is where the connection to Pureplay stands.
type ConnState string

const (
	StateOffline        ConnState = "offline"         // Pureplay not reachable (closed, restarting, accessories off)
	StateConnecting     ConnState = "connecting"      //
	StatePairing        ConnState = "pairing"         // pair sent; a new app may wait silently in Pureplay's queue
	StatePairingPending ConnState = "pairing_pending" // the approval prompt is showing in Pureplay
	StateConnected      ConnState = "connected"       // paired and subscribed
	StateRemoved        ConnState = "removed"         // the player removed the app: pairing again
	StateDenied         ConnState = "denied"          // denied, or new apps are off: stopped until Retry
	StateTimedOut       ConnState = "timed_out"       // nobody approved in time: stopped until Retry
	StateRateLimited    ConnState = "rate_limited"    // waiting as Pureplay asked
	StateUnsupported    ConnState = "unsupported"     // Pureplay speaks a different protocol version
)

// Status describes the connection.
type Status struct {
	State            ConnState
	Message          string   // human readable
	Scopes           []string // "read", and "control" when the player allowed it
	GameVersion      string
	ServerInstanceID string
	// MinorVersion is the API minor version from hello (1 = API 1.1 additions available; 0 on
	// older builds), known before the first snapshot.
	MinorVersion int
	Game         string // from hello, e.g. "Pureplay"
	// ConnectionID changes on every socket and ServerInstanceID when Pureplay restarts: compare them
	// to tell a dropped socket from a game restart.
	ConnectionID string
	// Capabilities is exactly what this Pureplay build supports (from hello); see Supports.
	Capabilities Capabilities
	// ClientID is the id Pureplay gave this app when it paired ("" before then).
	ClientID string
	// PairingExpires is when the approval prompt showing in Pureplay times out (StatePairingPending
	// only; zero otherwise).
	PairingExpires time.Time
}

// Supports reports whether this Pureplay build sends an event. name may be an exact name or a
// family wildcard ("shot.*"), matched as a subscription filter is (case-insensitive). False before
// hello has arrived.
func (s Status) Supports(name string) bool { return s.Capabilities.has(s.Capabilities.Events, name) }

// SupportsCommand reports whether this Pureplay build knows a command ("aim.set"). Whether the game
// accepts it right now is Readiness.Allows.
func (s Status) SupportsCommand(name string) bool {
	return s.Capabilities.has(s.Capabilities.Commands, name)
}

// HasSnapshotSection reports whether this build's snapshot has a section ("scorecard", "wagers").
func (s Status) HasSnapshotSection(name string) bool {
	return s.Capabilities.has(s.Capabilities.SnapshotSections, name)
}

// Config sets up a Client. Only ClientName is required.
type Config struct {
	URL           string     // default DefaultURL
	ClientName    string     // shown to the player in Pureplay's approval prompt
	ClientVersion string     // default "1.0"
	Tokens        TokenStore // where the pairing token is kept; default: memory only
	// Events limits the subscription (exact names or "family.*"); empty = everything.
	// The tracked State needs at least: state.snapshot, shot.*, player.*, lie.changed, turn.changed,
	// hole.*, match.*, phase.changed, context.invalidated.
	Events []string
	// RefreshInterval asks for a fresh snapshot this often as a safety net for changes Pureplay
	// doesn't announce (e.g. entering the driving range from the menu). Default 10 s; negative = off.
	RefreshInterval time.Duration
	CommandTimeout  time.Duration // default 3 s
	Logf            func(format string, args ...any)
	Dialer          *websocket.Dialer
}

// Client is one connection to Pureplay: pairing, reconnecting, live State and commands.
// Use New, then run Run in a goroutine.
type Client struct {
	cfg Config

	mu       sync.Mutex
	conn     *websocket.Conn
	status   Status
	st       tracker
	pending  map[string]chan envelope
	reqN     int
	lastSeq  int64
	halt     bool
	retry    chan struct{}
	writeMu  sync.Mutex
	onEvent  []func(Event)
	onChange []func()
	snapshot json.RawMessage
	// resyncQueued: a state.get is already scheduled, so further events in the burst don't add one.
	resyncQueued bool
	snapshotAt   time.Time // when the last snapshot arrived
}

// maxClientName is the longest client name Pureplay accepts in pair.
const maxClientName = 64

// New makes a Client. Nothing connects until Run. A ClientName over 64 characters is cut to 64.
func New(cfg Config) *Client {
	if cfg.URL == "" {
		cfg.URL = DefaultURL
	}
	if utf8.RuneCountInString(cfg.ClientName) > maxClientName {
		// Pureplay refuses a longer name with bad_request and the client would wait in pairing forever.
		cfg.ClientName = string([]rune(cfg.ClientName)[:maxClientName])
		if cfg.Logf != nil {
			cfg.Logf("pureplay: ClientName is longer than %d characters; using %q", maxClientName, cfg.ClientName)
		}
	}
	if cfg.ClientVersion == "" {
		cfg.ClientVersion = "1.0"
	}
	if cfg.Tokens == nil {
		cfg.Tokens = &MemoryTokenStore{}
	}
	if cfg.RefreshInterval == 0 {
		cfg.RefreshInterval = 10 * time.Second
	}
	if cfg.CommandTimeout == 0 {
		cfg.CommandTimeout = 3 * time.Second
	}
	if cfg.Dialer == nil {
		cfg.Dialer = &websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	}
	return &Client{cfg: cfg, status: Status{State: StateOffline, Message: "Not connected yet"},
		st: newTracker(), pending: map[string]chan envelope{}, retry: make(chan struct{}, 1)}
}

func (c *Client) logf(format string, args ...any) {
	if c.cfg.Logf != nil {
		c.cfg.Logf(format, args...)
	}
}

// OnEvent registers a callback for every event, after State has been updated. Callbacks run on the
// connection's reader goroutine: return quickly.
func (c *Client) OnEvent(f func(Event)) { c.mu.Lock(); c.onEvent = append(c.onEvent, f); c.mu.Unlock() }

// OnChange registers a callback for any change of State or Status. Callbacks can run at the same
// time from more than one goroutine: the connection's reader, and any goroutine whose aim command
// just completed. Make them safe for that (and quick).
func (c *Client) OnChange(f func()) { c.mu.Lock(); c.onChange = append(c.onChange, f); c.mu.Unlock() }

func (c *Client) changed() {
	c.mu.Lock()
	fs := append([]func(){}, c.onChange...)
	c.mu.Unlock()
	for _, f := range fs {
		f()
	}
}

// Status returns the connection status.
func (c *Client) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.status
	s.Scopes = append([]string(nil), s.Scopes...)
	s.Capabilities = s.Capabilities.clone()
	return s
}

// CanControl reports whether the app is connected with the "control" scope.
func (c *Client) CanControl() bool {
	s := c.Status()
	return s.State == StateConnected && contains(s.Scopes, "control")
}

// LastSnapshot returns the most recent state snapshot exactly as received (useful for debugging).
func (c *Client) LastSnapshot() json.RawMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append(json.RawMessage(nil), c.snapshot...)
}

func (c *Client) setStatus(s ConnState, msg string) { // c.mu held
	if c.status.State != s || c.status.Message != msg {
		c.logf("pureplay [%s] %s", s, msg)
	}
	c.status.State, c.status.Message = s, msg
	if s != StatePairingPending {
		c.status.PairingExpires = time.Time{}
	}
}

// Retry reconnects now, also after a denial or a timed-out approval (which otherwise stop retrying).
func (c *Client) Retry() {
	c.mu.Lock()
	c.halt = false
	if c.conn != nil {
		c.conn.Close()
	}
	c.mu.Unlock()
	select {
	case c.retry <- struct{}{}:
	default:
	}
}

// Run connects and stays connected until ctx ends, reconnecting with a 1 s..30 s backoff.
func (c *Client) Run(ctx context.Context) error {
	backoff := []time.Duration{1, 2, 4, 8, 16, 30}
	attempt := 0
	go func() {
		<-ctx.Done()
		c.mu.Lock()
		if c.conn != nil {
			c.conn.Close()
		}
		c.mu.Unlock()
	}()
	for ctx.Err() == nil {
		c.mu.Lock()
		halted := c.halt
		c.mu.Unlock()
		if halted {
			select {
			case <-c.retry:
				attempt = 0
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		wait, paired := c.session(ctx)
		if paired {
			attempt = 0
		}
		if wait == 0 {
			wait = backoff[min(attempt, len(backoff)-1)] * time.Second
			attempt++
		}
		select {
		case <-time.After(wait):
		case <-c.retry:
			attempt = 0
		case <-ctx.Done():
		}
	}
	c.mu.Lock()
	c.setStatus(StateOffline, "Stopped")
	c.mu.Unlock()
	return ctx.Err()
}

// session runs one connection until it closes; it returns how long to wait (0 = normal backoff).
func (c *Client) session(ctx context.Context) (time.Duration, bool) {
	c.mu.Lock()
	c.setStatus(StateConnecting, "Connecting to Pureplay")
	c.mu.Unlock()
	c.changed()
	d := *c.cfg.Dialer
	d.Subprotocols = []string{"binary"} // the only subprotocol Pureplay offers
	conn, _, err := d.DialContext(ctx, c.cfg.URL, nil)
	if err != nil {
		c.mu.Lock()
		c.setStatus(StateOffline, "Pureplay is not reachable (closed, restarting, or accessories off)")
		c.mu.Unlock()
		c.changed()
		return 0, false
	}
	c.mu.Lock()
	c.conn, c.lastSeq = conn, 0
	c.mu.Unlock()

	paired := false
	var refusal *apiError
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return c.closed(conn, err, refusal), paired
		}
		var m envelope
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m.Type {
		case "hello":
			var h Hello
			json.Unmarshal(m.Data, &h)
			c.mu.Lock()
			if h.Version != ProtocolVersion {
				c.halt = true
				c.setStatus(StateUnsupported, fmt.Sprintf("Pureplay offers accessory protocol v%d; this client speaks v%d.", h.Version, ProtocolVersion))
				c.mu.Unlock()
				conn.Close()
				continue
			}
			if c.status.ServerInstanceID != "" && c.status.ServerInstanceID != h.ServerInstanceID {
				c.st = newTracker() // Pureplay restarted: drop cached state
			}
			c.status.ServerInstanceID, c.status.GameVersion, c.status.MinorVersion = h.ServerInstanceID, h.GameVersion, h.MinorVersion
			c.status.Game, c.status.ConnectionID, c.status.Capabilities = h.Game, h.ConnectionID, h.Capabilities
			c.setStatus(StatePairing, "Pairing")
			c.mu.Unlock()
			t, _ := c.cfg.Tokens.Load()
			var tok any
			if t.Token != "" {
				tok = t.Token
			}
			c.send(map[string]any{"type": "pair", "id": "pair", "data": map[string]any{"client": c.cfg.ClientName, "version": c.cfg.ClientVersion, "token": tok}})
			c.changed()
		case "pairing.pending":
			var p struct {
				ExpiresInSec float64 `json:"expiresInSec"`
			}
			json.Unmarshal(m.Data, &p)
			c.mu.Lock()
			if p.ExpiresInSec > 0 {
				c.status.PairingExpires = time.Now().Add(time.Duration(p.ExpiresInSec * float64(time.Second)))
			}
			c.setStatus(StatePairingPending, fmt.Sprintf("Approve %q in Pureplay (allow it to change aim and club for control).", c.cfg.ClientName))
			c.mu.Unlock()
			c.changed()
		case "paired":
			var p struct {
				Token, ClientID string
				Scopes          []string
			}
			json.Unmarshal(m.Data, &p)
			if p.Token != "" {
				if err := c.cfg.Tokens.Save(Token{p.Token, p.ClientID}); err != nil {
					c.logf("pureplay: saving the pairing token: %v", err)
				}
			}
			paired = true
			c.mu.Lock()
			c.status.Scopes, c.status.ClientID = p.Scopes, p.ClientID
			if contains(p.Scopes, "control") {
				c.setStatus(StateConnected, "Connected with control")
			} else {
				c.setStatus(StateConnected, fmt.Sprintf("Connected read-only: to control, remove %q in Pureplay Settings > Accessories and approve it again with control", c.cfg.ClientName))
			}
			c.mu.Unlock()
			sub := map[string]any{"snapshot": true}
			if len(c.cfg.Events) > 0 {
				sub["events"] = c.cfg.Events
			}
			c.send(map[string]any{"type": "subscribe", "id": "sub-1", "data": sub})
			if c.cfg.RefreshInterval > 0 {
				go c.refreshLoop(conn)
			}
			c.changed()
		case "response":
			if m.ID != nil {
				c.mu.Lock()
				ch := c.pending[*m.ID]
				delete(c.pending, *m.ID)
				c.mu.Unlock()
				if ch != nil {
					ch <- m
					continue
				}
			}
			if m.OK != nil && !*m.OK && m.Error != nil {
				refusal = m.Error
				c.logf("pureplay refused (%s): %s", m.Error.Code, m.Error.Message)
			}
		case "event":
			c.onMessageEvent(m)
		}
	}
}

func (c *Client) onMessageEvent(m envelope) {
	name := strings.ToLower(m.Event)
	gap := false
	c.mu.Lock()
	if m.Seq != nil {
		gap = c.lastSeq != 0 && *m.Seq != c.lastSeq+1 && name != "state.snapshot"
		c.lastSeq = *m.Seq
	}
	if name == "state.snapshot" {
		c.snapshot = append(json.RawMessage(nil), m.Data...)
		c.snapshotAt = time.Now()
	}
	resync := c.st.apply(name, m.Data)
	if (gap || resync) && !c.resyncQueued {
		// One shot raises shot.completed, phase.changed, turn.changed and shot.initialized within
		// milliseconds; wait a moment so the whole burst costs a single snapshot.
		c.resyncQueued = true
		time.AfterFunc(resyncDelay, func() {
			c.mu.Lock()
			c.resyncQueued = false
			c.mu.Unlock()
			c.RequestSnapshot()
		})
	}
	evs := append([]func(Event){}, c.onEvent...)
	c.mu.Unlock()
	ev := Event{Name: name, Time: m.Time, RequestID: m.RequestID, Data: m.Data}
	if m.Seq != nil {
		ev.Seq = *m.Seq
	}
	for _, f := range evs {
		f(ev)
	}
	c.changed()
}

func (c *Client) closed(conn *websocket.Conn, err error, refusal *apiError) time.Duration {
	code := 0
	var ce *websocket.CloseError
	if errors.As(err, &ce) {
		code = ce.Code
	}
	defer c.changed()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == conn {
		c.conn = nil
	}
	c.status.Scopes = nil
	c.st.ready = nil
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	if c.halt && code == 0 {
		// We closed the socket ourselves after stopping for good (an unsupported protocol
		// version): keep that status rather than reporting Pureplay as unreachable.
		return 0
	}
	switch code {
	case CloseUnauthorised:
		c.cfg.Tokens.Clear()
		c.setStatus(StateRemoved, "Pureplay removed this app or rejected its token. Pairing again: approve it in Pureplay.")
		return 2 * time.Second
	case CloseForbidden:
		c.halt = true
		msg := `Denied, or "Ask about new apps" is off (Pureplay Settings > Accessories). Call Retry when ready.`
		if refusal != nil && refusal.Message != "" {
			msg = refusal.Message
		}
		c.setStatus(StateDenied, msg)
	case ClosePairTimeout:
		c.halt = true
		c.setStatus(StateTimedOut, "Nobody approved the request in Pureplay in time. Call Retry to ask again.")
	case CloseRateLimited:
		ms := 30000.0
		if refusal != nil && refusal.RetryAfterMs > 0 {
			ms = math.Max(refusal.RetryAfterMs, 1000)
		}
		c.setStatus(StateRateLimited, fmt.Sprintf("Pureplay is turning requests away; retrying in %.0f s.", ms/1000))
		return time.Duration(ms) * time.Millisecond
	default:
		c.setStatus(StateOffline, "Pureplay is not reachable (closed, restarting, or accessories off)")
	}
	return 0
}

// send writes one message. Pureplay sends binary frames but only reads text frames from apps:
// a "pair" sent as a binary frame is silently ignored.
func (c *Client) send(v any) error {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return errors.New("not connected to Pureplay")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return conn.WriteMessage(websocket.TextMessage, b)
}

// RequestSnapshot asks for a fresh state snapshot (read-only; State updates when it arrives).
func (c *Client) RequestSnapshot() error {
	c.mu.Lock()
	c.reqN++
	id := fmt.Sprintf("s-%d", c.reqN)
	c.mu.Unlock()
	return c.send(map[string]any{"type": "state.get", "id": id})
}

// resyncDelay is how long a resync waits for the rest of an event burst.
const resyncDelay = 100 * time.Millisecond

func (c *Client) refreshLoop(conn *websocket.Conn) {
	t := time.NewTicker(c.cfg.RefreshInterval)
	defer t.Stop()
	for range t.C {
		c.mu.Lock()
		same := c.conn == conn
		// The poll is only a safety net: skip it when a snapshot arrived recently anyway.
		fresh := time.Since(c.snapshotAt) < c.cfg.RefreshInterval/2
		c.mu.Unlock()
		if !same {
			return
		}
		if !fresh {
			c.RequestSnapshot()
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
