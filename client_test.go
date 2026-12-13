package accessory

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func startClient(t *testing.T, m *mockPureplay, tokens TokenStore) (*Client, context.CancelFunc) {
	t.Helper()
	c := New(Config{URL: m.url(), ClientName: "Test App", Tokens: tokens, RefreshInterval: -1, Logf: t.Logf})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx)
	}()
	// Wait for Run to return: it logs through t.Logf, which must not be called after the test ends.
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("client did not stop within 5s of cancel")
		}
	})
	waitFor(t, "connected", func() bool { return c.Status().State == StateConnected })
	waitFor(t, "snapshot", func() bool { return c.State().Active() != nil })
	return c, cancel
}

func TestPairingSavesTokenAndReusesIt(t *testing.T) {
	m := newMock(t)
	tokens := FileTokenStore(filepath.Join(t.TempDir(), "token.json"))
	c, cancel := startClient(t, m, tokens)
	if !c.CanControl() {
		t.Fatalf("no control: %+v", c.Status())
	}
	if c.Status().MinorVersion != 1 {
		t.Errorf("minor version from hello: %+v", c.Status())
	}
	if tok, _ := tokens.Load(); tok.Token != "PPA-TEST-1" {
		t.Fatalf("token not saved: %+v", tok)
	}
	if m.binaryIgnored != 0 {
		t.Fatalf("client sent %d binary frames; Pureplay ignores those", m.binaryIgnored)
	}
	cancel()
	waitFor(t, "stopped", func() bool { return c.Status().State == StateOffline })

	// a second run with the saved token is not prompted again
	startClient(t, m, tokens)
	if m.prompts != 1 || m.pairs != 2 {
		t.Fatalf("prompts %d, pairs %d; want 1 prompt over 2 pairings", m.prompts, m.pairs)
	}
}

func TestStateFromSnapshot(t *testing.T) {
	m := newMock(t)
	c, _ := startClient(t, m, nil)
	s := c.State()
	p := s.Active()
	if p.Name != "Tester" || p.ClubName() != "Modern 7-Iron" || len(p.Bag) != 5 {
		t.Fatalf("player: %+v", p)
	}
	if s.Mode() != ModeCourse || !s.OnTee() || s.OnGreen() {
		t.Errorf("mode %s, onTee %v, onGreen %v", s.Mode(), s.OnTee(), s.OnGreen())
	}
	if d, ok := s.DistanceToPinM(); !ok || d != 300 {
		t.Errorf("distance %v %v", d, ok)
	}
	if h, ok := s.ElevationToPinM(); !ok || h != 2 {
		t.Errorf("elevation %v %v", h, ok)
	}
}

func TestClubCommands(t *testing.T) {
	m := newMock(t)
	c, _ := startClient(t, m, nil)
	ctx := context.Background()
	club := func() string { return c.State().Active().ClubID }

	if _, err := c.ClubNext(ctx); err != nil {
		t.Fatal(err)
	}
	m.event("player.club_changed", ClubChanged{PlayerID: 0, Current: ptr("GapWedge"), CurrentClubID: ptr("gw")}, nil)
	waitFor(t, "club change event", func() bool { return club() == "gw" })

	// two clubs share GapWedge: by type gets the first, by name the 52°
	if r, err := c.ClubByType(ctx, "GapWedge"); err != nil || *r.ClubID != "gw" {
		t.Fatalf("by type: %v %v", r.ClubID, err)
	}
	if r, err := c.ClubByName(ctx, "52°"); err != nil || *r.ClubID != "w52" {
		t.Fatalf("by name: %v %v", r.ClubID, err)
	}
	if _, err := c.ClubByType(ctx, "Wood3"); !IsCommandError(err, "bad_request") {
		t.Fatalf("missing club: %v", err)
	}

	// putter toggle goes to the putter and back to the club held before it
	m.event("player.club_changed", ClubChanged{PlayerID: 0, Current: ptr("Iron7"), CurrentClubID: ptr("i7")}, nil)
	waitFor(t, "7 iron", func() bool { return club() == "i7" })
	if r, err := c.PutterToggle(ctx); err != nil || *r.ClubID != "pt" {
		t.Fatalf("to putter: %v %v", r.ClubID, err)
	}
	m.event("player.club_changed", ClubChanged{PlayerID: 0, Current: ptr("Putter"), CurrentClubID: ptr("pt")}, nil)
	waitFor(t, "putter", func() bool { return club() == "pt" })
	if r, err := c.PutterToggle(ctx); err != nil || *r.ClubID != "i7" {
		t.Fatalf("back from putter: %v %v", r.ClubID, err)
	}
}

func TestAimHelpers(t *testing.T) {
	m := newMock(t)
	c, _ := startClient(t, m, nil)
	ctx := context.Background()
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

	// no aim marker: rotate from the pin (300, 0), not the world origin
	r, err := c.AimRotate(ctx, 90)
	if err != nil || r.Aim == nil || !near(r.Aim[0], 0) || !near(r.Aim[1], 300) {
		t.Fatalf("rotate 90° right from the pin: %v %v", r.Aim, err)
	}
	if a := c.State().Active().Aim; a == nil || !near(a[1], 300) {
		t.Fatalf("state aim not updated from the reply: %v", a)
	}
	if r, err = c.AimMove(ctx, 10, 0); err != nil || !near(r.Aim[1], 310) {
		t.Fatalf("move 10 m farther: %v %v", r.Aim, err)
	}
	if r, err = c.AimAt(ctx, 50, -5); err != nil || !near(r.Aim[0], 50) || !near(r.Aim[2], 2) {
		t.Fatalf("aim at: %v %v", r.Aim, err)
	}
	if r, err = c.AimReset(ctx); err != nil || r.Aim != nil {
		t.Fatalf("reset: %v %v", r.Aim, err)
	}
	if _, err = c.AimMove(ctx, -400, 0); !IsCommandError(err, "bad_request") {
		t.Fatalf("behind the ball should be refused: %v", err)
	}
}

func TestReadOnlyRefusesCommands(t *testing.T) {
	m := newMock(t)
	m.scopes = []string{"read"}
	c, _ := startClient(t, m, nil)
	if c.CanControl() {
		t.Fatal("read-only pairing reported control")
	}
	if _, err := c.ClubNext(context.Background()); !IsCommandError(err, "forbidden_scope") {
		t.Fatalf("got %v", err)
	}
}

func TestRateLimitedCarriesRetryAfter(t *testing.T) {
	m := newMock(t)
	c, _ := startClient(t, m, nil)
	_, err := c.Command(context.Background(), "test.rate_limited", nil)
	var ce *CommandError
	if !errors.As(err, &ce) || ce.Code != "rate_limited" || ce.RetryAfter != 50*time.Millisecond {
		t.Fatalf("got %#v", err)
	}
}

func TestLongClientNameIsCut(t *testing.T) {
	m := newMock(t)
	name := strings.Repeat("é", 70)
	c := New(Config{URL: m.url(), ClientName: name, RefreshInterval: -1})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	waitFor(t, "pair sent", func() bool { return len(m.sent("pair")) > 0 })
	sent := m.sent("pair")[0]["data"].(map[string]any)["client"].(string)
	if sent != strings.Repeat("é", 64) {
		t.Fatalf("pair client name has %d characters, want 64", utf8.RuneCountInString(sent))
	}
}

func TestFileTokenStoreSave(t *testing.T) {
	dir := t.TempDir()
	f := FileTokenStore(filepath.Join(dir, "nested", "token.json"))
	if err := f.Save(Token{Token: "A", ClientID: "c"}); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(Token{Token: "B", ClientID: "c"}); err != nil {
		t.Fatal(err)
	}
	if tok, err := f.Load(); err != nil || tok.Token != "B" {
		t.Fatalf("load: %+v %v", tok, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "nested", "*.tmp")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(string(f)); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, want 0600", fi.Mode().Perm())
		}
	}
	// a directory that can't be created is reported, not ignored
	blocker := filepath.Join(dir, "file")
	os.WriteFile(blocker, nil, 0o600)
	if err := FileTokenStore(filepath.Join(blocker, "token.json")).Save(Token{Token: "C"}); err == nil {
		t.Error("Save under a file succeeded")
	}
}

func TestRemovedAppClearsTokenAndPairsAgain(t *testing.T) {
	m := newMock(t)
	tokens := &MemoryTokenStore{}
	c, _ := startClient(t, m, tokens)
	m.newToken = "PPA-TEST-2"
	m.closeWith(CloseUnauthorised)
	waitFor(t, "re-paired with a new token", func() bool { tok, _ := tokens.Load(); return tok.Token == "PPA-TEST-2" })
	waitFor(t, "connected again", func() bool { return c.Status().State == StateConnected })
}

func TestDeniedStopsUntilRetry(t *testing.T) {
	m := newMock(t)
	c, _ := startClient(t, m, nil)
	m.closeWith(CloseForbidden)
	waitFor(t, "denied", func() bool { return c.Status().State == StateDenied })
	time.Sleep(1500 * time.Millisecond)
	if c.Status().State != StateDenied {
		t.Fatal("reconnected by itself after a denial")
	}
	c.Retry()
	waitFor(t, "connected after Retry", func() bool { return c.Status().State == StateConnected })
}

func TestUnsupportedVersionKeepsItsStatus(t *testing.T) {
	m := newMock(t)
	m.version = 2
	c := New(Config{URL: m.url(), ClientName: "Test App", RefreshInterval: -1, Logf: t.Logf})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	waitFor(t, "unsupported", func() bool { return c.Status().State == StateUnsupported })
	time.Sleep(300 * time.Millisecond) // the socket close that follows must not overwrite it
	if s := c.Status(); s.State != StateUnsupported {
		t.Fatalf("status after the close: %s (%s), want unsupported", s.State, s.Message)
	}
	if n := len(m.sent("pair")); n != 0 {
		t.Fatalf("sent %d pair messages to an unsupported version", n)
	}
}

func TestSeqGapAndShotsResync(t *testing.T) {
	m := newMock(t)
	c, _ := startClient(t, m, nil)
	before := len(m.sent("state.get"))
	m.skipSeq()
	m.event("player.aim_changed", AimChanged{PlayerID: 0, Current: &Vec3{1, 2, 3}}, nil)
	waitFor(t, "state.get after a seq gap", func() bool { return len(m.sent("state.get")) > before })

	before = len(m.sent("state.get"))
	m.event("shot.launched", ShotLaunched{ShotID: "s1", BallSpeedMs: ptr(60.0)}, nil)
	m.event("shot.completed", ShotCompleted{ShotID: "s1", CarryM: ptr(150.0), TotalM: ptr(160.0)}, nil)
	waitFor(t, "last shot", func() bool { s := c.State(); return s.LastShot != nil && s.ShotsCompleted == 1 })
	if ls := c.State().LastShot; *ls.BallSpeedMs != 60 || *ls.CarryM != 150 {
		t.Errorf("last shot %+v", ls)
	}
	waitFor(t, "state.get after a shot", func() bool { return len(m.sent("state.get")) > before })
}

func TestShotBurstCostsOneSnapshot(t *testing.T) {
	m := newMock(t)
	startClient(t, m, nil)
	time.Sleep(200 * time.Millisecond)
	before := len(m.sent("state.get"))
	for _, e := range []string{"shot.completed", "phase.changed", "turn.changed", "shot.initialized"} {
		m.event(e, map[string]any{"shotId": "s1"}, nil)
	}
	waitFor(t, "a resync", func() bool { return len(m.sent("state.get")) > before })
	time.Sleep(300 * time.Millisecond)
	if n := len(m.sent("state.get")) - before; n != 1 {
		t.Fatalf("%d state.get requests for one shot's events, want 1", n)
	}
}

func TestRefreshSkipsWhenSnapshotIsFresh(t *testing.T) {
	m := newMock(t)
	c := New(Config{URL: m.url(), ClientName: "Test App", RefreshInterval: 400 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	waitFor(t, "connected", func() bool { return c.Status().State == StateConnected })
	// Keep snapshots arriving through other means: the poll should stay quiet.
	stop := time.Now().Add(1200 * time.Millisecond)
	for time.Now().Before(stop) {
		m.event("state.snapshot", m.snap, nil)
		time.Sleep(50 * time.Millisecond)
	}
	if n := len(m.sent("state.get")); n != 0 {
		t.Fatalf("%d refresh polls while snapshots were fresh, want 0", n)
	}
	// Once they stop, the poll resumes.
	waitFor(t, "a refresh poll", func() bool { return len(m.sent("state.get")) > 0 })
}

func TestEventsCallback(t *testing.T) {
	m := newMock(t)
	got := make(chan Event, 10)
	c := New(Config{URL: m.url(), ClientName: "Test App", RefreshInterval: -1})
	c.OnEvent(func(e Event) {
		if e.Name == "lie.changed" {
			got <- e
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)
	waitFor(t, "connected", func() bool { return c.Status().State == StateConnected })
	m.event("lie.changed", LieChanged{PlayerID: 0, Surface: ptr("Fairway")}, nil)
	select {
	case e := <-got:
		if c.State().Lie() != "Fairway" || e.Seq == 0 {
			t.Errorf("lie %q, seq %d", c.State().Lie(), e.Seq)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no lie.changed callback")
	}
}

func TestHelloCapabilitiesAndIDs(t *testing.T) {
	m := newMock(t)
	c := New(Config{URL: m.url(), ClientName: "t", RefreshInterval: -1})
	var mu sync.Mutex
	var pending []Status
	c.OnChange(func() {
		if s := c.Status(); s.State == StatePairingPending {
			mu.Lock()
			pending = append(pending, s)
			mu.Unlock()
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	waitFor(t, "connected", func() bool { return c.Status().State == StateConnected })

	s := c.Status()
	if s.Game != "Pureplay" || s.ConnectionID != "c-1" || s.ClientID != "client-1" {
		t.Errorf("ids: %+v", s)
	}
	if !s.Supports("shot.completed") || !s.Supports("SHOT.*") || !s.Supports("score.*") || s.Supports("wagers.updated") || s.Supports("replay.*") {
		t.Errorf("Supports: %+v", s.Capabilities)
	}
	if !s.SupportsCommand("club.set") || s.SupportsCommand("aim.set") || !s.HasSnapshotSection("scorecard") || s.HasSnapshotSection("wagers") {
		t.Errorf("commands/sections: %+v", s.Capabilities)
	}
	if !s.PairingExpires.IsZero() {
		t.Errorf("PairingExpires kept after pairing: %v", s.PairingExpires)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(pending) == 0 {
		t.Fatal("never saw pairing_pending")
	}
	if d := time.Until(pending[0].PairingExpires); d < 50*time.Second || d > 61*time.Second {
		t.Errorf("PairingExpires in %v, want about 60 s", d)
	}
	s.Capabilities.Events[0] = "changed"
	if c.Status().Capabilities.Events[0] == "changed" {
		t.Error("Status shares Capabilities with the client")
	}
}
