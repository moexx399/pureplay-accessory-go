package accessory

import (
	"encoding/json"
	"math"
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
type LastShot struct {
	ShotCompleted
	BallSpeedMs *float64
}

// Mode is what the player is doing.
type Mode string

const (
	ModeMenu   Mode = "menu"   // main menu, loading
	ModeRange  Mode = "range"  // driving range / practice areas
	ModeCourse Mode = "course" // a round on a course
)

// State is a copy of what the client knows, safe to keep and read.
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

// IsCourse reports a round on a real course hole.
func (s State) IsCourse() bool {
	return s.Session != nil && s.Session.MatchActive && s.Course != nil && s.Course.HoleCount > 0 &&
		s.Hole != nil && s.Hole.Number > 0 && s.Hole.Par > 0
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

// OnGreen reports that the active ball is on the green. Pureplay's lie and club can still say
// "Green" / "Putter" from the previous hole when the player is on the next tee, so the snapshot's
// per-hole flag and stroke count decide; the lie is only a fallback.
func (s State) OnGreen() bool {
	p := s.Active()
	if p == nil {
		return false
	}
	if p.Hole != nil {
		if p.Hole.Strokes == 0 {
			return false
		}
		return p.Hole.OnGreen
	}
	d, ok := s.DistanceToPinM()
	return s.Lie() == "Green" && ok && d > 0 && d < 60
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
	launches map[string]float64
	last     *LastShot
	shots    int
}

func newTracker() tracker {
	return tracker{players: map[int]*Player{}, launches: map[string]float64{}}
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
		t.lie = ""
		if s.Lie != nil {
			t.lie = str(s.Lie.Surface)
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
		if json.Unmarshal(raw, &d) == nil && d.Surface != nil {
			t.lie = *d.Surface
		}
	case "shot.launched":
		var d ShotLaunched
		if json.Unmarshal(raw, &d) == nil && d.BallSpeedMs != nil {
			if len(t.launches) > 50 {
				t.launches = map[string]float64{}
			}
			t.launches[d.ShotID] = *d.BallSpeedMs
		}
	case "shot.completed":
		var d ShotCompleted
		if json.Unmarshal(raw, &d) == nil {
			ls := &LastShot{ShotCompleted: d}
			if v, ok := t.launches[d.ShotID]; ok {
				ls.BallSpeedMs = &v
			}
			t.last = ls
		}
		t.shots++
		return true
	case "context.invalidated", "turn.changed", "player.joined", "player.changed", "hole.started", "hole.completed",
		"match.started", "match.ended", "match.paused", "match.resumed", "phase.changed", "shot.initialized", "shot.cancelled":
		// Entering the driving range from the menu sends none of the course events, so phase changes
		// and new shot setups also refresh the snapshot.
		return true
	}
	return false
}

func (t *tracker) copy() State {
	s := State{LieSurface: t.lie, Players: map[int]Player{}, ShotsCompleted: t.shots}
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
