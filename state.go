package accessory

import (
	"encoding/json"
	"math"
	"strings"
)

// Player is one player as last reported (snapshot plus later events).
type Player struct {
	PlayerID        int
	Name            string
	IsLocal         bool
	Club            string // club type, e.g. "Iron7" or "Putter"
	ClubID          string // "" when the held club isn't a bag entry
	Bag             []BagClub
	Ball            *Vec3
	Aim             *Vec3 // nil when Pureplay hides the aim marker (it does on and near the green)
	Lie             string
	DistanceToHoleM *float64 // as Pureplay reports it; can lag a hole behind (see State.DistanceToPinM)
	Hole            *PlayerHole
	// PreviousClubID is the last non-putter club held, so a "putter toggle" can go back to it.
	PreviousClubID string
}

// ClubName is the held club's name from the bag ("Modern 7-Iron"). Pureplay sometimes reports the
// club's type without its bag id (e.g. while a round loads); then the first bag club of that type
// names it. The type itself is returned when the bag has no such club.
func (p Player) ClubName() string {
	if p.ClubID != "" {
		for _, c := range p.Bag {
			if c.ClubID == p.ClubID {
				return c.Name
			}
		}
	}
	for _, c := range p.Bag {
		if c.Type == p.Club && p.Club != "" {
			return c.Name
		}
	}
	return p.Club
}

// LastShot is the most recent completed shot, with the launch ball speed when it was seen.
// Measured and Club come from shot.completed, else from shot.launched (club data often arrives
// only with the completed shot, and is nil on the launch).
type LastShot struct {
	ShotCompleted
	BallSpeedMs *float64
	// Launched is the shot.launched for this shot (what the ball flew with, plus Projected), or
	// nil when it wasn't seen.
	Launched *ShotLaunched
}

// Mode is what the player is doing.
type Mode string

const (
	ModeMenu   Mode = "menu"   // main menu, loading
	ModeRange  Mode = "range"  // driving range / practice areas
	ModeCourse Mode = "course" // a round on a course
)

// State is a copy of what the client knows, safe to keep and read from any goroutine. Pointer
// fields (Player.Ball and Aim, Hole.Pin, and the values inside LieEffect, Conditions and LastShot)
// still point at the values the client holds. The client never changes those in place, so reading
// them is safe, but don't write through them: copy the value first if you need to change it.
type State struct {
	Session        *Session
	Course         *Course
	Hole           *Hole
	Turn           *Turn
	Readiness      *Readiness
	LieSurface     string // from lie.changed (current); see Lie()
	Players        map[int]Player
	LastShot       *LastShot
	ShotsCompleted int // completed shots seen on this connection
	// LaunchMonitor is the monitor's state (ball detected, armed), or nil on builds that don't send it.
	LaunchMonitor *LaunchMonitor
	// InFlight: a shot was launched and hasn't completed yet. Pureplay's readiness stays "ready"
	// while the ball flies, so this is the way to tell.
	InFlight bool
	// LieEffect is the current lie's power/spin range and elevations (API 1.1), nil before one is seen.
	LieEffect *LieEffect
	// Conditions is the round's weather, wind included (API 1.1), nil outside a round.
	Conditions *Conditions
}

// State returns a copy of the current state.
func (c *Client) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st.copy()
}

// ActivePlayerID is the player who is up (from readiness, else the turn).
func (s State) ActivePlayerID() (int, bool) {
	if s.Readiness != nil && s.Readiness.PlayerID != nil {
		return *s.Readiness.PlayerID, true
	}
	if s.Turn != nil && s.Turn.ActiveShooterID != nil {
		return *s.Turn.ActiveShooterID, true
	}
	return 0, false
}

// Active is the player who is up, or nil.
func (s State) Active() *Player {
	id, ok := s.ActivePlayerID()
	if !ok {
		return nil
	}
	p, ok := s.Players[id]
	if !ok {
		return nil
	}
	return &p
}

// Mode says menu, range or course. Practice areas report an active match with no holes
// (Floating Island: matchActive true, holeCount 0). The driving range can still read as "no match"
// from a snapshot taken in the menu, so a game that is waiting for a shot is never the menu.
func (s State) Mode() Mode {
	active := s.Session != nil && s.Session.MatchActive
	waiting := s.Readiness != nil && s.Readiness.Ready
	switch {
	case !active && !waiting:
		return ModeMenu
	case s.IsCourse():
		return ModeCourse
	default:
		return ModeRange
	}
}

// IsCourse reports a round on a real course hole. Driving ranges can be built as small courses
// (Mountain Range reports 7 holes and a par), so a session Mode that says practice wins.
func (s State) IsCourse() bool {
	return s.Session != nil && s.Session.MatchActive && !s.IsPractice() && s.Course != nil && s.Course.HoleCount > 0 &&
		s.Hole != nil && s.Hole.Number > 0 && s.Hole.Par > 0
}

// IsPractice reports a practice session from Pureplay's own session mode ("DrivingRange", or any
// mode naming a range or practice) or a running drill. Older builds don't send these; then it is false
// and Mode falls back to the hole count.
func (s State) IsPractice() bool {
	if s.Session == nil {
		return false
	}
	m := strings.ToLower(s.Session.Mode)
	if strings.Contains(m, "range") || strings.Contains(m, "practice") {
		return true
	}
	d := strings.TrimSpace(string(s.Session.Drill))
	return d != "" && d != "null"
}

// Pin is the current hole's pin, or nil.
func (s State) Pin() *Vec3 {
	if s.Hole == nil {
		return nil
	}
	return s.Hole.Pin
}

// Lie is the active player's lie: lie.changed first (current), else the player's snapshot lie.
func (s State) Lie() string {
	if s.LieSurface != "" {
		return s.LieSurface
	}
	if p := s.Active(); p != nil {
		return p.Lie
	}
	return ""
}

// DistanceToPinM is the straight-line distance from the active ball to the pin, which matches the
// game's HUD. (The snapshot's distanceToHoleM can still be the previous hole's after a new hole starts.)
func (s State) DistanceToPinM() (float64, bool) {
	p, pin := s.Active(), s.Pin()
	if p != nil && p.Ball != nil && pin != nil {
		return math.Hypot(pin[0]-p.Ball[0], pin[1]-p.Ball[1]), true
	}
	if p != nil && p.DistanceToHoleM != nil {
		return *p.DistanceToHoleM, true
	}
	return 0, false
}

// ElevationToPinM is the pin's height minus the ball's (positive = uphill). It matches the ▲/▼
// on Pureplay's flag label.
func (s State) ElevationToPinM() (float64, bool) {
	p, pin := s.Active(), s.Pin()
	if p == nil || p.Ball == nil || pin == nil {
		return 0, false
	}
	return pin[2] - p.Ball[2], true
}

// OnTee reports that the active player hasn't played a stroke on this course hole yet.
func (s State) OnTee() bool {
	p := s.Active()
	return s.IsCourse() && p != nil && p.Hole != nil && p.Hole.Strokes == 0
}

// teeOnGreenM is how close to this hole's pin a ball that hasn't been played yet must be for
// Pureplay's on-green flag to count. Putting-course holes start on the green (up to about 25 yd);
// a real tee is much further away.
const teeOnGreenM = 40

// OnGreen reports that the active ball is on the green. Pureplay's lie, club and per-hole on-green
// flag can still say "Green" / "Putter" from the previous hole when the player is on the next tee,
// so before the first stroke the flag only counts when the ball is near this hole's pin (putting
// courses, where every hole starts on the green). After that the flag decides; the lie is a fallback.
func (s State) OnGreen() bool {
	p := s.Active()
	if p == nil {
		return false
	}
	if p.Hole != nil {
		if p.Hole.Strokes == 0 {
			pin := s.Pin()
			if !p.Hole.OnGreen || p.Ball == nil || pin == nil {
				return false
			}
			return math.Hypot(pin[0]-p.Ball[0], pin[1]-p.Ball[1]) < teeOnGreenM
		}
		return p.Hole.OnGreen
	}
	d, ok := s.DistanceToPinM()
	return s.Lie() == "Green" && ok && d > 0 && d < 60
}

// Putting reports that the active player is putting: on the green, or holding the putter anywhere
// but the tee (a putt from the fringe, or the putter on the range). A putter still in hand from the
// last hole doesn't count on the next tee.
func (s State) Putting() bool {
	if s.OnGreen() {
		return true
	}
	p := s.Active()
	return p != nil && p.Club == "Putter" && !s.OnTee()
}

// ---------------------------------------------------------------- tracking (internal)

type tracker struct {
	session  *Session
	course   *Course
	hole     *Hole
	turn     *Turn
	ready    *Readiness
	lie      string
	players  map[int]*Player
	launches map[string]ShotLaunched
	last     *LastShot
	shots    int
	lm       *LaunchMonitor
	flying   bool
	effect   *LieEffect
	cond     *Conditions
}

func newTracker() tracker {
	return tracker{players: map[int]*Player{}, launches: map[string]ShotLaunched{}}
}

func (t *tracker) player(id int) *Player {
	p := t.players[id]
	if p == nil {
		p = &Player{PlayerID: id}
		t.players[id] = p
	}
	return p
}

func (t *tracker) noteClub(id int, club, clubID string) {
	p := t.player(id)
	p.Club, p.ClubID = club, clubID
	if clubID != "" && club != "" && club != "Putter" {
		p.PreviousClubID = clubID
	}
}

func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// apply updates the state from one event; it returns true when a fresh snapshot is wanted.
func (t *tracker) apply(name string, raw json.RawMessage) bool {
	switch name {
	case "state.snapshot":
		var s Snapshot
		if json.Unmarshal(raw, &s) != nil {
			return false
		}
		t.session, t.course, t.hole, t.turn, t.ready = s.Session, s.Course, s.Hole, s.Turn, s.Readiness
		if s.LaunchMonitor != nil {
			t.lm = s.LaunchMonitor
		}
		t.lie, t.effect = "", nil
		if s.Lie != nil {
			t.lie = str(s.Lie.Surface)
			e := s.Lie.LieEffect
			t.effect = &e
		}
		t.cond = nil
		if s.Settings != nil {
			t.cond = s.Settings.Conditions
		}
		seen := map[int]bool{}
		for _, sp := range s.Players {
			seen[sp.PlayerID] = true
			p := t.player(sp.PlayerID)
			p.Name, p.IsLocal, p.Bag, p.Ball, p.Aim = sp.Name, sp.IsLocal, sp.Bag, sp.Ball, sp.Aim
			p.Lie, p.DistanceToHoleM, p.Hole = str(sp.Lie), sp.DistanceToHoleM, sp.Hole
			t.noteClub(sp.PlayerID, str(sp.Club), str(sp.ClubID))
		}
		for id := range t.players {
			if !seen[id] {
				delete(t.players, id)
			}
		}
	case "shot.ready_changed":
		var r Readiness
		if json.Unmarshal(raw, &r) == nil {
			t.ready = &r
		}
	case "player.club_changed":
		var d ClubChanged
		if json.Unmarshal(raw, &d) == nil {
			t.noteClub(d.PlayerID, str(d.Current), str(d.CurrentClubID))
		}
	case "player.aim_changed":
		var d AimChanged
		if json.Unmarshal(raw, &d) == nil {
			t.player(d.PlayerID).Aim = d.Current
		}
	case "player.bag_changed":
		var d BagChanged
		if json.Unmarshal(raw, &d) == nil {
			t.player(d.PlayerID).Bag = d.Bag
		}
	case "player.left":
		var d struct {
			PlayerID int `json:"playerId"`
		}
		if json.Unmarshal(raw, &d) == nil {
			delete(t.players, d.PlayerID)
		}
	case "lie.changed":
		var d LieChanged
		if json.Unmarshal(raw, &d) == nil {
			if d.Surface != nil {
				t.lie = *d.Surface
			}
			e := d.LieEffect
			t.effect = &e
		}
	case "match.settings_changed":
		var d struct {
			Settings *Settings `json:"settings"`
		}
		if json.Unmarshal(raw, &d) == nil && d.Settings != nil {
			t.cond = d.Settings.Conditions
		}
	case "session.mode_changed":
		// API 1.1: the session mode or drill changed (e.g. menu to driving range, which raises no
		// match or hole events). Apply it now so Mode() is right before the snapshot arrives.
		var d struct {
			MatchID *string         `json:"matchId"`
			Mode    *string         `json:"mode"`
			Drill   json.RawMessage `json:"drill"`
		}
		if json.Unmarshal(raw, &d) == nil {
			if t.session == nil {
				t.session = &Session{}
			}
			s := *t.session // copy: State copies made earlier share nothing with the new value
			s.MatchID, s.Mode, s.Drill = d.MatchID, str(d.Mode), d.Drill
			t.session = &s
		}
		return true
	case "launch_monitor.connected", "launch_monitor.disconnected",
		"launch_monitor.ready_changed", "launch_monitor.armed", "launch_monitor.disarmed":
		var d LaunchMonitor
		if json.Unmarshal(raw, &d) == nil {
			t.lm = &d
		}
	case "shot.initialized", "shot.cancelled":
		t.flying = false
		return true // a new shot setup refreshes the snapshot (see below)
	case "shot.launched":
		t.flying = true
		var d ShotLaunched
		if json.Unmarshal(raw, &d) == nil {
			if len(t.launches) > 50 {
				t.launches = map[string]ShotLaunched{}
			}
			t.launches[d.ShotID] = d
		}
	case "shot.completed":
		t.flying = false
		var d ShotCompleted
		if json.Unmarshal(raw, &d) == nil {
			ls := &LastShot{ShotCompleted: d}
			if l, ok := t.launches[d.ShotID]; ok {
				ls.Launched, ls.BallSpeedMs = &l, l.BallSpeedMs
				if ls.Measured == nil {
					ls.Measured = l.Measured
				}
				if !ls.Club.Measured() && l.Club.Measured() {
					ls.Club = l.Club
				}
				delete(t.launches, d.ShotID)
			}
			t.last = ls
			t.shots++ // only shots that decoded: apps watch this counter for a new LastShot
		}
		return true
	case "context.invalidated", "turn.changed", "player.joined", "player.changed", "hole.started", "hole.completed",
		"match.started", "match.ended", "match.paused", "match.resumed", "phase.changed":
		// Entering the driving range from the menu sends none of the course events, so phase changes
		// and new shot setups also refresh the snapshot.
		return true
	}
	return false
}

func (t *tracker) copy() State {
	s := State{LieSurface: t.lie, Players: map[int]Player{}, ShotsCompleted: t.shots, InFlight: t.flying}
	if t.lm != nil {
		v := *t.lm
		s.LaunchMonitor = &v
	}
	if t.effect != nil {
		v := *t.effect
		s.LieEffect = &v
	}
	if t.cond != nil {
		v := *t.cond
		s.Conditions = &v
	}
	if t.session != nil {
		v := *t.session
		s.Session = &v
	}
	if t.course != nil {
		v := *t.course
		s.Course = &v
	}
	if t.hole != nil {
		v := *t.hole
		s.Hole = &v
	}
	if t.turn != nil {
		v := *t.turn
		v.RemainingPlayerIDs = append([]int(nil), v.RemainingPlayerIDs...)
		s.Turn = &v
	}
	if t.ready != nil {
		v := *t.ready
		v.AllowedCommands = append([]string(nil), v.AllowedCommands...)
		v.Blockers = append([]string(nil), v.Blockers...)
		s.Readiness = &v
	}
	for id, p := range t.players {
		v := *p
		v.Bag = append([]BagClub(nil), p.Bag...)
		if p.Hole != nil {
			h := *p.Hole
			v.Hole = &h
		}
		s.Players[id] = v
	}
	if t.last != nil {
		v := *t.last
		s.LastShot = &v
	}
	return s
}
