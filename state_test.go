package accessory

import (
	"encoding/json"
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
	// seen live: putting course (Ozarks National, "Putting" tees, par 2): the first stroke is on the green
	putBall := &Vec3{52 - 3.2, 22.4, 0.7}
	if !course(Player{Club: "Putter", Ball: putBall, Hole: &PlayerHole{Strokes: 0, OnGreen: true}}, "Green").OnGreen() {
		t.Error("putting-course tee is on the green")
	}
	if course(Player{Ball: putBall, Hole: &PlayerHole{Strokes: 0, OnGreen: false}}, "Green").OnGreen() {
		t.Error("near the pin but the snapshot says off the green")
	}
	// putting: on the green, or the putter off the green, but not a leftover putter on the tee
	if !course(Player{Club: "Putter", Ball: ball, Hole: &PlayerHole{Strokes: 2}}, "Fringe").Putting() {
		t.Error("putter from the fringe is putting")
	}
	if tee.Putting() || course(Player{Club: "Iron7", Ball: ball, Hole: &PlayerHole{Strokes: 2}}, "Fairway").Putting() {
		t.Error("leftover putter on the tee, or an iron, is not putting")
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

// Seen live (API 1.1, 2026-11-30): the Mountain Range driving range is a 7-hole "course" with a par,
// and only session.mode says it is a range.
func TestDrivingRangeFromSessionMode(t *testing.T) {
	rng := State{Session: &Session{APIMinorVersion: 1, Mode: "DrivingRange", MatchActive: true, Drill: json.RawMessage("null")},
		Course: &Course{CourseID: "MountainRange", DisplayName: "Mountain Range", HoleCount: 7, TotalPar: 27},
		Hole:   &Hole{Number: 1, Par: 4}, Readiness: &Readiness{PlayerID: ptr(0), Ready: true},
		Players: map[int]Player{0: {Club: "Driver", Hole: &PlayerHole{Strokes: 0}}}}
	if rng.Mode() != ModeRange || rng.IsCourse() || !rng.IsPractice() || rng.OnTee() {
		t.Errorf("driving range: mode %s, course %v, practice %v, onTee %v", rng.Mode(), rng.IsCourse(), rng.IsPractice(), rng.OnTee())
	}
	// a drill also counts as practice
	drill := rng
	drill.Session = &Session{MatchActive: true, Mode: "", Drill: json.RawMessage(`{"id":"wedges"}`)}
	if drill.Mode() != ModeRange {
		t.Error("drill not practice")
	}
	// an 18-hole round with a non-practice mode, and an older build without mode, stay courses
	round := rng
	round.Session = &Session{MatchActive: true, Mode: "Stroke"}
	round.Course = &Course{HoleCount: 18}
	old := round
	old.Session = &Session{MatchActive: true}
	if round.Mode() != ModeCourse || old.Mode() != ModeCourse {
		t.Errorf("round %s, older build %s", round.Mode(), old.Mode())
	}
	// the new fields decode from Pureplay's JSON (note its "aPIversion" spelling)
	var s Session
	json.Unmarshal([]byte(`{"aPIversion":1,"apiMinorVersion":1,"mode":"DrivingRange","drill":null,"matchActive":true}`), &s)
	if s.APIVersion != 1 || s.APIMinorVersion != 1 || s.Mode != "DrivingRange" {
		t.Errorf("decoded %+v", s)
	}
}

// Seen live (2026-12-02): readiness stays true while the ball flies; the monitor's own state says
// whether a ball is down.
func TestLaunchMonitorAndInFlight(t *testing.T) {
	tr := newTracker()
	tr.apply("state.snapshot", json.RawMessage(`{"launchMonitor":{"name":"Square Omni","connection":"Connected","connected":true,"readyState":"NotReady","ballDetection":true,"ballDetected":false,"armed":false}}`))
	if s := tr.copy(); s.LaunchMonitor == nil || s.LaunchMonitor.BallReady() || s.InFlight {
		t.Fatalf("snapshot: %+v", s.LaunchMonitor)
	}
	tr.apply("launch_monitor.ready_changed", json.RawMessage(`{"name":"Square Omni","connection":"Connected","connected":true,"readyState":"BallDetected","ballDetection":true,"ballDetected":true,"armed":true}`))
	if !tr.copy().LaunchMonitor.BallReady() {
		t.Error("ball detected and armed")
	}
	tr.apply("shot.launched", json.RawMessage(`{"shotId":"a","playerId":0,"ballSpeedMs":40}`))
	if !tr.copy().InFlight {
		t.Error("in flight after launch")
	}
	tr.apply("shot.completed", json.RawMessage(`{"shotId":"a","playerId":0}`))
	if tr.copy().InFlight {
		t.Error("landed after completed")
	}
	tr.apply("shot.launched", json.RawMessage(`{"shotId":"b","playerId":0}`))
	tr.apply("shot.cancelled", json.RawMessage(`{"shotId":"b"}`))
	if tr.copy().InFlight {
		t.Error("cancelled shot is not in flight")
	}
	var nilLM *LaunchMonitor
	if nilLM.BallReady() {
		t.Error("nil monitor")
	}
}

func TestShotData11(t *testing.T) {
	tr := newTracker()
	tr.apply("shot.launched", json.RawMessage(`{"shotId":"s1","playerId":0,"ballSpeedMs":61.2,
		"measured":{"ballSpeedMs":64.1,"launchAngleDeg":17.9,"directionDeg":-1.5,"totalSpinRpm":6100,"spinAxisDeg":-2.6,"backSpinRpm":6094,"sideSpinRpm":-277},
		"club":null,
		"projected":{"carryM":151.3,"apexM":27.0,"offlineM":-3.8,"curveM":0.2,"descentAngleDeg":46.1}}`))
	tr.apply("shot.completed", json.RawMessage(`{"shotId":"s1","playerId":0,"carryM":138.4,"offlineM":2.1,"descentAngleDeg":44,
		"club":{"headSpeedMs":38.2,"smashFactor":1.41,"attackAngleDeg":-3.1,"pathDeg":1.2,"faceAngleDeg":-0.4,"dynamicLoftDeg":21.5,"impactPointXMm":6.5,"impactPointYMm":-3.0}}`))
	ls := tr.copy().LastShot
	if ls == nil || *ls.BallSpeedMs != 61.2 || ls.Launched == nil || *ls.Launched.Projected.CarryM != 151.3 {
		t.Fatalf("launch data: %+v", ls)
	}
	if ls.Measured == nil || *ls.Measured.BallSpeedMs != 64.1 {
		t.Errorf("measured should come from the launch: %+v", ls.Measured)
	}
	if !ls.Club.Measured() || *ls.Club.SmashFactor != 1.41 || *ls.OfflineM != 2.1 || *ls.DescentAngleDeg != 44 {
		t.Errorf("completed club data: %+v", ls)
	}
	if x, y, ok := ls.Club.ImpactPoint(); !ok || x != 6.5 || y != -3 {
		t.Errorf("impact point %v %v %v", x, y, ok)
	}
	// zeros mean "not measured"; the launch's real club data wins over a zeroed completed one
	tr.apply("shot.launched", json.RawMessage(`{"shotId":"s2","club":{"headSpeedMs":40,"pathDeg":0,"impactPointXMm":0,"impactPointYMm":0}}`))
	tr.apply("shot.completed", json.RawMessage(`{"shotId":"s2","club":{"headSpeedMs":0,"smashFactor":0,"pathDeg":0,"faceAngleDeg":0}}`))
	ls = tr.copy().LastShot
	if !ls.Club.Measured() || *ls.Club.HeadSpeedMs != 40 {
		t.Errorf("club from launch: %+v", ls.Club)
	}
	if _, _, ok := ls.Club.ImpactPoint(); ok {
		t.Error("0,0 impact point is not measured")
	}
	var none *ShotClub
	if none.Measured() {
		t.Error("nil club")
	}
	var imp ShotImpact
	json.Unmarshal([]byte(`{"shotId":"s1","playerId":0,"kind":"water","surface":"Water","bounced":true}`), &imp)
	if imp.Kind != "water" || !imp.Bounced || str(imp.Surface) != "Water" {
		t.Errorf("impact %+v", imp)
	}
}

func TestUndecodableShotIsNotCounted(t *testing.T) {
	tr := newTracker()
	tr.apply("shot.completed", json.RawMessage(`{"shotId":"a","carryM":100}`))
	tr.apply("shot.completed", json.RawMessage(`{"shotId":7`))
	if s := tr.copy(); s.ShotsCompleted != 1 || s.LastShot.ShotID != "a" {
		t.Errorf("shots %d, last %+v", s.ShotsCompleted, s.LastShot)
	}
}

func TestLieEffectAndWind(t *testing.T) {
	tr := newTracker()
	tr.apply("state.snapshot", json.RawMessage(`{"settings":{"format":"StrokePlay","conditions":{"wind":"LightBreeze","windSpeedMs":2.579,"windTowardDeg":0}},
		"lie":{"surface":"Rough","powerMinPct":85,"powerMaxPct":95,"spinMinPct":60,"spinMaxPct":80,"elevationToAimM":3.2,"elevationToPinM":-1.4}}`))
	s := tr.copy()
	if s.Conditions == nil || *s.Conditions.WindSpeedMs != 2.579 || s.LieEffect == nil || *s.LieEffect.PowerMinPct != 85 || *s.LieEffect.ElevationToPinM != -1.4 {
		t.Fatalf("snapshot: %+v %+v", s.Conditions, s.LieEffect)
	}
	tr.apply("lie.changed", json.RawMessage(`{"playerId":1,"surface":"Fairway","powerMinPct":100,"powerMaxPct":100,"spinMinPct":100,"spinMaxPct":100,"elevationToAimM":null,"elevationToPinM":null}`))
	tr.apply("match.settings_changed", json.RawMessage(`{"matchId":"m","settings":{"conditions":{"windSpeedMs":4.6,"windTowardDeg":225}}}`))
	s = tr.copy()
	if s.Lie() != "Fairway" || *s.LieEffect.PowerMaxPct != 100 || s.LieEffect.ElevationToPinM != nil || *s.Conditions.WindTowardDeg != 225 {
		t.Fatalf("events: %q %+v %+v", s.Lie(), s.LieEffect, s.Conditions)
	}
	tr.apply("state.snapshot", json.RawMessage(`{"settings":null,"lie":null}`))
	if s = tr.copy(); s.Conditions != nil || s.LieEffect != nil {
		t.Fatal("cleared at the menu")
	}

	// world +Y is south. Wind toward north, shot played north (-Y): helping; south (+Y): into you; east (+X): right to left
	c := &Conditions{WindSpeedMs: ptrF(10 / MetresPerSecondToMph), WindTowardDeg: ptrF(0)}
	for _, tc := range []struct {
		to  Vec3
		dir float64
	}{{Vec3{0, -100, 0}, 0}, {Vec3{0, 100, 0}, 180}, {Vec3{100, 0, 0}, 270}, {Vec3{-100, 0, 0}, 90}} {
		w := WindAlong(c, Vec3{}, tc.to, 0)
		if math.Abs(w.Mph-10) > 1e-9 || math.Abs(w.DirDeg-tc.dir) > 1e-9 {
			t.Errorf("to %v: %+v, want dir %v", tc.to, w, tc.dir)
		}
	}
	if head, _ := WindAlong(c, Vec3{}, Vec3{0, 100, 0}, 0).Components(); math.Abs(head-10) > 1e-9 {
		t.Errorf("into you: head %v", head)
	}
	if WindAlong(nil, Vec3{}, Vec3{1, 1, 0}, 0) != nil {
		t.Error("no conditions")
	}
}

func ptrF(v float64) *float64 { return &v }

// Bent Tree hole 8 on 2026-12-03: wind toward 0° (north); Pureplay's arrow showed it blowing SSE
// down the screen, i.e. about 160° from the target line.
func TestWindMatchesGame(t *testing.T) {
	c := &Conditions{WindSpeedMs: ptrF(2.579), WindTowardDeg: ptrF(0)}
	w := WindAlong(c, Vec3{449.188, 24.208, 46.83}, Vec3{393.219, 177.706, 46.53}, 0)
	if w.DirDeg < 150 || w.DirDeg > 170 {
		t.Errorf("dir %v, want about 160 (SSE)", w.DirDeg)
	}
}
