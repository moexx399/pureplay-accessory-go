package accessory

import (
	"encoding/json"
	"testing"
)

func ev(tr *tracker, name, js string) bool { return tr.apply(name, json.RawMessage(js)) }

func TestStateTracksTheWholeSnapshot(t *testing.T) {
	tr := newTracker()
	ev(&tr, "state.snapshot", string(snapshotJSON()))
	s := tr.copy()
	p := s.Players[1]
	switch {
	case p.Handedness != "RH" || p.ProfileID != "p-77c1" || *p.TeamIndex != 0 || *p.Handicap != 8 ||
		p.TotalStrokes != 31 || p.ToPar != 2 || p.Tee != "Standard" || p.Color != "#D32F2F" || p.ColorName != "Red":
		t.Errorf("player: %+v", p)
	case len(s.ScorecardFor(1)) != 1 || s.ScorecardFor(2) != nil:
		t.Errorf("scorecard: %+v", s.Scorecard)
	case s.Wagers == nil || s.Ruling == nil || s.Shot == nil || s.Shot.State != "AwaitingLaunch":
		t.Errorf("wagers/ruling/shot: %+v %+v %+v", s.Wagers, s.Ruling, s.Shot)
	case s.ActiveLie == nil || *s.ActiveLie.SlopeUpDownDeg != 1.2 || s.ActiveLie.NormalWorld == nil:
		t.Errorf("lie: %+v", s.ActiveLie)
	case s.Settings != nil || s.Conditions != nil:
		t.Errorf("settings should be nil: %+v", s.Settings)
	}
}

func TestStateFollowsEvents(t *testing.T) {
	tr := newTracker()
	ev(&tr, "state.snapshot", string(snapshotJSON()))
	before := tr.copy()

	// Rulings: required sets it, a resolve for another ruling doesn't clear it, its own does.
	ev(&tr, "ruling.required", `{"rulingId":"ruling-10","shotId":"s","playerId":1,"outcome":"Unplayable","reason":"r","allowedActions":["TakeDrop","AcceptShot"],"blocksPlay":false}`)
	if r := tr.copy().Ruling; r == nil || r.RulingID != "ruling-10" {
		t.Fatalf("ruling.required: %+v", r)
	}
	ev(&tr, "ruling.resolved", `{"rulingId":"ruling-9","resolved":true}`)
	ev(&tr, "ruling.resolved", `{"rulingId":"ruling-10","selectedAction":"TakeDrop","penaltyStrokes":1,"resolved":true}`)
	if r := tr.copy().Ruling; r != nil {
		t.Fatalf("ruling not cleared: %+v", r)
	}

	// Score: totals and the hole move without a snapshot; earlier State copies keep their values.
	ev(&tr, "score.updated", `{"matchId":"m","playerId":1,"holeNumber":7,"holeStrokes":3,"totalStrokes":34,"holedOut":true,"putts":1,"gimme":true,"final":true,"reason":"hole_completed"}`)
	p := tr.copy().Players[1]
	if p.TotalStrokes != 34 || p.Hole.Strokes != 3 || !p.Hole.HoledOut || p.Hole.Putts != 1 || !p.Hole.Gimme {
		t.Fatalf("score.updated: %+v %+v", p, p.Hole)
	}
	if b := before.Players[1]; b.TotalStrokes != 31 || b.Hole.Strokes != 2 {
		t.Fatalf("an earlier State copy changed: %+v %+v", b, b.Hole)
	}

	// Wagers and settings are replaced whole.
	ev(&tr, "wagers.updated", `{"matchId":"m","changedHoles":[],"wagers":{"enabled":false,"skins":null,"holes":[],"leaders":null}}`)
	if w := tr.copy().Wagers; w == nil || w.Enabled || w.Skins != nil {
		t.Fatalf("wagers.updated: %+v", w)
	}
	ev(&tr, "match.settings_changed", `{"matchId":"m","settings":{"format":"Stroke","conditions":{"windSpeedMs":3},"putting":{"mode":"SimPutting","gimme":true,"gimmeRadiusM":1.5}}}`)
	if s := tr.copy(); s.Settings == nil || s.Settings.Putting.GimmeRadiusM == nil || s.Conditions == nil || *s.Conditions.WindSpeedMs != 3 {
		t.Fatalf("settings: %+v", s.Settings)
	}

	// The shot: launched moves it to Resolving, completed clears it.
	ev(&tr, "shot.initialized", `{"shotId":"s2","playerId":1,"holeNumber":7,"strokeNumber":3}`)
	if sh := tr.copy().Shot; sh == nil || sh.ShotID != "s2" || sh.State != "AwaitingLaunch" {
		t.Fatalf("shot.initialized: %+v", sh)
	}
	ev(&tr, "shot.launched", `{"shotId":"s2","playerId":1,"powerPct":90}`)
	if sh := tr.copy().Shot; sh.State != "Resolving" {
		t.Fatalf("shot.launched: %+v", sh)
	}
	ev(&tr, "shot.completed", `{"shotId":"s2","playerId":1,"concededStrokes":1}`)
	if s := tr.copy(); s.Shot != nil || s.LastShot.ConcededStrokes != 1 || *s.LastShot.Launched.PowerPct != 90 {
		t.Fatalf("shot.completed: %+v %+v", s.Shot, s.LastShot)
	}

	// The lie keeps the full detail.
	ev(&tr, "lie.changed", `{"playerId":1,"surface":"Rough","normalWorld":[0,0,1],"slopeUpDownDeg":-2,"slopeLeftRightDeg":0.5,"slopeFrame":"target_line","reason":"ball_at_rest","powerMinPct":80}`)
	if l := tr.copy().ActiveLie; l == nil || *l.Surface != "Rough" || *l.SlopeUpDownDeg != -2 || *l.PowerMinPct != 80 {
		t.Fatalf("lie.changed: %+v", l)
	}

	// Replays, pause.
	ev(&tr, "replay.started", `{"matchId":"m","shotId":"s2","playerId":1,"holeNumber":7,"strokeNumber":3}`)
	if r := tr.copy().Replay; r == nil || r.ShotID != "s2" {
		t.Fatalf("replay.started: %+v", r)
	}
	ev(&tr, "replay.ended", `{"matchId":"m","shotId":"s2","playerId":1}`)
	if r := tr.copy().Replay; r != nil {
		t.Fatalf("replay.ended: %+v", r)
	}
	ev(&tr, "match.paused", `{"matchId":"m"}`)
	if !tr.copy().Session.Paused || before.Session.Paused {
		t.Fatal("match.paused")
	}
	ev(&tr, "match.resumed", `{"matchId":"m"}`)
	if tr.copy().Session.Paused {
		t.Fatal("match.resumed")
	}

	// player.changed updates identity only; player.joined adds a whole player.
	ev(&tr, "player.changed", `{"playerId":1,"current":{"playerId":1,"name":"Joseph","handedness":"LH","club":null},"reason":"name_changed"}`)
	if p := tr.copy().Players[1]; p.Name != "Joseph" || p.Handedness != "LH" || p.Club != "Iron7" || p.TotalStrokes != 34 {
		t.Fatalf("player.changed: %+v", p)
	}
	ev(&tr, "player.joined", `{"playerId":3,"name":"Ann","handedness":"RH","club":"Driver","tee":"Forward","totalStrokes":0}`)
	if p := tr.copy().Players[3]; p.Name != "Ann" || p.Club != "Driver" || p.Tee != "Forward" {
		t.Fatalf("player.joined: %+v", p)
	}

	// context.invalidated drops what can no longer be trusted.
	ev(&tr, "replay.started", `{"shotId":"x","playerId":1}`)
	ev(&tr, "context.invalidated", `{"reason":"loading","matchId":null}`)
	if s := tr.copy(); s.Replay != nil || s.Shot != nil || s.Ruling != nil {
		t.Fatalf("context.invalidated kept: %+v %+v %+v", s.Replay, s.Shot, s.Ruling)
	}
}

// One field of the wrong type no longer costs the whole event.
func TestTrackerIsLenient(t *testing.T) {
	tr := newTracker()
	ev(&tr, "score.updated", `{"playerId":1,"holeStrokes":2,"totalStrokes":9,"holeResult":7}`)
	if p := tr.copy().Players[1]; p.TotalStrokes != 9 || p.Hole.Strokes != 2 {
		t.Fatalf("lenient score.updated: %+v", p)
	}
}
