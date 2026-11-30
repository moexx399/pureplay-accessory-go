package accessory

import (
	"math"
	"testing"
)

func TestMode(t *testing.T) {
	st := func(active bool, holes, hole, par int, ready bool) State {
		return State{Session: &Session{MatchActive: active}, Course: &Course{HoleCount: holes}, Hole: &Hole{Number: hole, Par: par}, Readiness: &Readiness{Ready: ready}}
	}
	cases := []struct {
		name string
		s    State
		want Mode
	}{
		{"main menu", st(false, 0, 0, 0, false), ModeMenu},
		// seen live: driving range while the last snapshot still said "no match"
		{"range waiting for a shot, stale no-match", st(false, 0, 0, 0, true), ModeRange},
		{"Floating Island practice", st(true, 0, 1, 4, true), ModeRange},
		{"course hole", st(true, 18, 5, 3, true), ModeCourse},
	}
	for _, c := range cases {
		if got := c.s.Mode(); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestOnGreenOnTee(t *testing.T) {
	course := func(p Player, lie string) State {
		return State{Session: &Session{MatchActive: true}, Course: &Course{HoleCount: 18}, Hole: &Hole{Number: 6, Par: 3, Pin: &Vec3{52, 0, 0.7}},
			Readiness: &Readiness{PlayerID: ptr(0), Ready: true}, LieSurface: lie, Players: map[int]Player{0: p}}
	}
	ball := &Vec3{0, 0, 0}
	// seen live: next tee, but lie and club still "Green" / "Putter" from the last hole
	tee := course(Player{Club: "Putter", Ball: ball, Hole: &PlayerHole{Strokes: 0, OnGreen: true}}, "Green")
	if tee.OnGreen() || !tee.OnTee() {
		t.Errorf("stale tee: onGreen %v onTee %v", tee.OnGreen(), tee.OnTee())
	}
	green := course(Player{Ball: ball, Hole: &PlayerHole{Strokes: 2, OnGreen: true}}, "Fairway")
	if !green.OnGreen() || green.OnTee() {
		t.Error("on the green per the snapshot flag")
	}
	off := course(Player{Ball: ball, Hole: &PlayerHole{Strokes: 2, OnGreen: false}}, "Green")
	if off.OnGreen() {
		t.Error("snapshot says off the green")
	}
	// no per-hole data: lie fallback, only near the pin
	if !course(Player{Ball: &Vec3{45, 0, 0}}, "Green").OnGreen() || course(Player{Ball: &Vec3{-100, 0, 0}}, "Green").OnGreen() {
		t.Error("lie fallback")
	}
}

func TestRotateAndMoveAim(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	ball, aim := Vec3{0, 0, 1}, Vec3{100, 0, 2}
	if v := RotateAim(ball, aim, 90); !near(v[0], 0) || !near(v[1], 100) || v[2] != 2 {
		t.Errorf("rotate right: %v", v)
	}
	if v, ok := MoveAim(ball, aim, 5, 0); !ok || !near(v[0], 105) {
		t.Errorf("forward: %v", v)
	}
	if v, ok := MoveAim(ball, aim, 0, 5); !ok || !near(v[1], 5) {
		t.Errorf("right: %v", v)
	}
	if moved, _ := MoveAim(ball, aim, 0, 1); (moved[1] > 0) != (RotateAim(ball, aim, 1)[1] > 0) {
		t.Error("a right move and a right rotation go to different sides")
	}
	if _, ok := MoveAim(ball, Vec3{4, 0, 0}, -5, 0); ok {
		t.Error("allowed the aim behind the ball")
	}
}

func TestReadPutt(t *testing.T) {
	near := func(a, b, tol float64) bool { return math.Abs(a-b) <= tol }
	// live check: Pureplay's flag showed 97 yd and ▲12'
	p := ReadPutt(Vec3{0, 0, 8.2088}, Vec3{88.42, 0, 11.7937}, 10, false)
	if p.Green || !near(p.Dist, 96.7, 0.2) || !near(p.Elev, 11.76, 0.05) {
		t.Errorf("approach: %+v", *p)
	}
	// 20 ft, 3 in uphill at Stimp 10 plays like about 24.5 ft
	up := ReadPutt(Vec3{0, 0, 0}, Vec3{20 * MetresPerFoot, 0, 3 * MetresPerInch}, 10, true)
	if !near(up.PlaysLike, 24.5, 0.3) {
		t.Errorf("uphill: %+v", *up)
	}
	down := ReadPutt(Vec3{0, 0, 3 * MetresPerInch}, Vec3{20 * MetresPerFoot, 0, 0}, 10, true)
	fast := ReadPutt(Vec3{0, 0, 3 * MetresPerInch}, Vec3{20 * MetresPerFoot, 0, 0}, 13, true)
	if !(down.PlaysLike < 20) || !(fast.PlaysLike < down.PlaysLike) {
		t.Errorf("downhill %.1f, fast %.1f", down.PlaysLike, fast.PlaysLike)
	}
	if ReadPutt(Vec3{0, 0, 1}, Vec3{3 * MetresPerFoot, 0, 0}, 10, true).PlaysLike < 0 {
		t.Error("negative plays-like")
	}
}

func TestClubName(t *testing.T) {
	bag := []BagClub{{ClubID: "gw", Type: "GapWedge", Name: "Modern Gap Wedge"}, {ClubID: "w52", Type: "GapWedge", Name: "Modern 52° Wedge"}, {ClubID: "lw", Type: "LobWedge", Name: "Modern 58° Wedge"}}
	cases := []struct {
		p    Player
		want string
	}{
		{Player{Club: "GapWedge", ClubID: "w52", Bag: bag}, "Modern 52° Wedge"}, // the id decides between same-type clubs
		{Player{Club: "LobWedge", Bag: bag}, "Modern 58° Wedge"},                // seen live: type without a bag id
		{Player{Club: "Iron7", Bag: bag}, "Iron7"},                              // not in the bag
	}
	for _, c := range cases {
		if got := c.p.ClubName(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.p.Club, got, c.want)
		}
	}
}

func TestApproachPlaysLike(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.05 }
	r := DefaultPlaysLikeRules
	// 150 yd, 15 ft up: +5 yd
	if a := ApproachPlaysLike(150, 15, nil, nil, r); !near(a.PlaysLikeYd, 155) || !near(a.ElevEffectYd, 5) {
		t.Errorf("elevation: %+v", a)
	}
	// 10 mph straight into you on 150 flat: +15 yd; same helping: -7.5 yd
	if a := ApproachPlaysLike(150, 0, &Wind{Mph: 10, DirDeg: 180}, nil, r); !near(a.PlaysLikeYd, 165) || !near(a.HeadMph, 10) {
		t.Errorf("headwind: %+v", a)
	}
	if a := ApproachPlaysLike(150, 0, &Wind{Mph: 10, DirDeg: 0}, nil, r); !near(a.PlaysLikeYd, 142.5) {
		t.Errorf("tailwind: %+v", a)
	}
	// 10 mph left to right on 150: no distance change, aim 7.5 yd left
	if a := ApproachPlaysLike(150, 0, &Wind{Mph: 10, DirDeg: 90}, nil, r); !near(a.PlaysLikeYd, 150) || !near(a.AimYd, -7.5) {
		t.Errorf("crosswind: %+v", a)
	}
	// rough at 90 % power: 150 plays like 166.7
	p := 90.0
	if a := ApproachPlaysLike(150, 0, nil, &p, r); !near(a.PlaysLikeYd, 166.67) || !near(a.LieEffectYd, 16.67) {
		t.Errorf("lie: %+v", a)
	}
}
