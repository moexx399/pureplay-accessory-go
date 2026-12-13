package accessory

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// mockPureplay behaves like Pureplay's accessory server for tests: binary frames out, only text
// frames read (a binary message from an app is ignored, as the real game does).
type mockPureplay struct {
	t   *testing.T
	srv *httptest.Server

	mu            sync.Mutex
	conn          *websocket.Conn
	seq           int64
	validToken    string
	newToken      string
	scopes        []string
	snap          Snapshot
	received      []map[string]any
	binaryIgnored int
	pairs         int
	prompts       int
	version       int // protocol version sent in hello
}

func newMock(t *testing.T) *mockPureplay {
	m := &mockPureplay{t: t, newToken: "PPA-TEST-1", scopes: []string{"read", "control"}, version: 1}
	m.snap = testSnapshot()
	up := websocket.Upgrader{Subprotocols: []string{"binary"}}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		m.mu.Lock()
		m.conn, m.seq = c, 0
		version := m.version
		m.mu.Unlock()
		m.write(map[string]any{"type": "hello", "data": map[string]any{"protocol": "ppaccessory", "version": version, "minorVersion": 1, "serverInstanceId": "srv-1", "gameVersion": "test",
			"game": "Pureplay", "connectionId": "c-1", "paired": false,
			"capabilities": map[string]any{"events": []string{"state.snapshot", "shot.launched", "shot.completed", "score.updated"},
				"commands": []string{"aim.nudge", "club.set"}, "snapshotSections": []string{"session", "scorecard"}}}})
		for {
			mt, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			if mt == websocket.BinaryMessage {
				m.mu.Lock()
				m.binaryIgnored++
				m.mu.Unlock()
				continue
			}
			var msg map[string]any
			json.Unmarshal(data, &msg)
			m.mu.Lock()
			m.received = append(m.received, msg)
			m.mu.Unlock()
			m.handle(msg)
		}
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockPureplay) url() string { return "ws" + strings.TrimPrefix(m.srv.URL, "http") + "/" }

func (m *mockPureplay) write(v any) {
	b, _ := json.Marshal(v)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn != nil {
		m.conn.WriteMessage(websocket.BinaryMessage, b)
	}
}

func (m *mockPureplay) event(name string, data any, extra map[string]any) {
	m.mu.Lock()
	m.seq++
	seq := m.seq
	m.mu.Unlock()
	msg := map[string]any{"type": "event", "event": name, "seq": seq, "time": "2026-11-29T00:00:00Z", "data": data}
	for k, v := range extra {
		msg[k] = v
	}
	m.write(msg)
}

func (m *mockPureplay) skipSeq() { m.mu.Lock(); m.seq += 3; m.mu.Unlock() }

func (m *mockPureplay) closeWith(code int) {
	m.mu.Lock()
	c := m.conn
	m.mu.Unlock()
	c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""), time.Now().Add(time.Second))
	c.Close()
}

func (m *mockPureplay) handle(msg map[string]any) {
	id, _ := msg["id"].(string)
	switch msg["type"] {
	case "pair":
		data, _ := msg["data"].(map[string]any)
		tok, _ := data["token"].(string)
		m.mu.Lock()
		m.pairs++
		valid := tok != "" && tok == m.validToken
		if !valid {
			m.prompts++
			m.validToken = m.newToken
		}
		token, scopes := m.validToken, m.scopes
		m.mu.Unlock()
		if !valid {
			m.write(map[string]any{"type": "pairing.pending", "data": map[string]any{"expiresInSec": 60}})
		}
		m.write(map[string]any{"type": "paired", "data": map[string]any{"token": token, "clientId": "client-1", "scopes": scopes}})
	case "subscribe":
		m.write(map[string]any{"type": "response", "id": id, "ok": true, "data": map[string]any{}})
		m.event("state.snapshot", m.snap, nil)
	case "state.get":
		m.event("state.snapshot", m.snap, map[string]any{"requestId": id})
	case "command":
		m.command(id, msg["command"].(string), msg["data"].(map[string]any))
	}
}

// command applies a command to the mock's single player and answers like Pureplay.
func (m *mockPureplay) command(id, name string, data map[string]any) {
	if name == "test.rate_limited" {
		m.write(map[string]any{"type": "response", "id": id, "ok": false, "error": map[string]any{"code": "rate_limited", "message": "Slow down.", "retryAfterMs": 50}})
		return
	}
	m.mu.Lock()
	p := &m.snap.Players[0]
	idx := 0
	for i, b := range p.Bag {
		if p.ClubID != nil && b.ClubID == *p.ClubID {
			idx = i
		}
	}
	set := func(i int) { p.Club, p.ClubID = &p.Bag[i].Type, &p.Bag[i].ClubID }
	resp := map[string]any{"playerId": p.PlayerID}
	ok := true
	switch name {
	case CmdClubNext:
		set(min(idx+1, len(p.Bag)-1))
	case CmdClubPrev:
		set(max(idx-1, 0))
	case CmdClubSet:
		ok = false
		for i, b := range p.Bag {
			if b.ClubID == data["clubId"] {
				set(i)
				ok = true
			}
		}
	case CmdAimSet:
		t := data["target"].([]any)
		aim := Vec3{t[0].(float64), t[1].(float64), t[2].(float64)}
		p.Aim = &aim
		resp["aim"] = aim
	case CmdAimReset:
		p.Aim = nil
		resp["aim"] = nil
	default:
		ok = false
	}
	resp["club"], resp["clubId"] = *p.Club, *p.ClubID
	m.mu.Unlock()
	if !ok {
		m.write(map[string]any{"type": "response", "id": id, "ok": false, "error": map[string]any{"code": "bad_request", "message": "no"}})
		return
	}
	m.write(map[string]any{"type": "response", "id": id, "ok": true, "data": resp})
}

func (m *mockPureplay) sent(typ string) []map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []map[string]any
	for _, r := range m.received {
		if r["type"] == typ {
			out = append(out, r)
		}
	}
	return out
}

func ptr[T any](v T) *T { return &v }

// testSnapshot: one local player on a course tee shot, bag with two GapWedge-type clubs.
func testSnapshot() Snapshot {
	bag := []BagClub{
		{ClubID: "drv", Type: "Driver", Name: "Modern Driver"},
		{ClubID: "i7", Type: "Iron7", Name: "Modern 7-Iron"},
		{ClubID: "gw", Type: "GapWedge", Name: "Modern Gap Wedge"},
		{ClubID: "w52", Type: "GapWedge", Name: "Modern 52° Wedge"},
		{ClubID: "pt", Type: "Putter", Name: "Modern Putter"},
	}
	return Snapshot{
		Session:   &Session{MatchActive: true, Phase: "AwaitShot"},
		Course:    &Course{CourseID: "Test", DisplayName: "Test Links", HoleCount: 18},
		Hole:      &Hole{Number: 1, Par: 4, Pin: &Vec3{300, 0, 2}},
		Turn:      &Turn{ActiveShooterID: ptr(0)},
		Readiness: &Readiness{PlayerID: ptr(0), Ready: true, Controllable: true, AllowedCommands: []string{CmdAimSet, CmdAimReset, CmdClubSet, CmdClubNext, CmdClubPrev}},
		Players: []SnapshotPlayer{{
			PlayerID: 0, Name: "Tester", IsLocal: true, Club: ptr("Iron7"), ClubID: ptr("i7"), Bag: bag,
			Ball: &Vec3{0, 0, 0}, Hole: &PlayerHole{Strokes: 0},
		}},
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}
