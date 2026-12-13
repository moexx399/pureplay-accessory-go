package accessory

import (
	"bytes"
	"encoding/json"
	"testing"
)

// The examples below are copied verbatim from Pureplay's docs/protocol.md (API 1.1, revised
// 2026-11-24), with the 1.1 additions merged into the 1.0 examples they extend. Each is decoded
// with DisallowUnknownFields, so a field the spec documents and this package doesn't capture fails
// the test.
var specExamples = []struct {
	name string
	json string
	into func() any
}{
	{"hello", `{
    "protocol": "ppaccessory", "version": 1, "minorVersion": 1, "game": "Pureplay", "gameVersion": "1.4.2",
    "paired": false, "connectionId": "c-8f21a3c0d4e5", "serverInstanceId": "s-3b90f1e2a7b8",
    "capabilities": {
      "events": ["state.snapshot"], "commands": ["aim.nudge"],
      "snapshotSections": ["session", "launchMonitor", "settings", "course", "hole", "turn",
                           "players", "scorecard", "wagers", "shot", "readiness", "lie", "ruling"] } }`,
		func() any { return new(Hello) }},
	{"shot.ready_changed", `{ "shotId": "shot-42", "playerId": 1, "ready": true, "controllable": true,
    "allowedCommands": ["aim.nudge", "aim.set", "aim.reset", "club.set", "club.next", "club.prev", "club.reset"],
    "blockers": [] }`, func() any { return new(Readiness) }},
	{"match.started", `{ "matchId": "match-123", "courseId": "StAndrews", "courseName": "St Andrews",
  "holeCount": 18, "totalPar": 72, "scoringModel": "Stroke",
  "isTeamGame": false, "playerIds": [1, 2], "roundPar": 36,
  "holes": [ { "number": 1, "par": 4, "strokeIndex": 11, "inPlay": true,
               "yardages": [ { "tee": "Championship", "yards": 376 }, { "tee": "Standard", "yards": 355 } ] } ],
  "settings": null }`, func() any { return new(MatchStarted) }},
	{"match.ended", `{ "matchId": "match-123", "reason": "completed",
  "standings": [ { "playerId": 1, "rank": 1, "totalStrokes": 71, "toPar": -1 },
                 { "playerId": 2, "rank": 2, "totalStrokes": 76, "toPar": 4 } ] }`, func() any { return new(MatchEnded) }},
	{"match.paused", `{ "matchId": "match-123" }`, func() any { return new(MatchRef) }},
	{"context.invalidated", `{ "reason": "loading", "matchId": null }`, func() any { return new(ContextInvalidated) }},
	{"hole.started", `{ "matchId": "match-123", "holeNumber": 7, "par": 4, "strokeIndex": 3,
  "yards": 410, "pin": [420.0, 91.0, 4.1], "playerIds": [1, 2] }`, func() any { return new(HoleStarted) }},
	{"hole.completed", `{ "matchId": "match-123", "holeNumber": 7,
  "results": [ { "playerId": 1, "holeStrokes": 3, "grossToPar": -1,
                 "netToPar": -2, "holeResult": "Birdie", "holedOut": true,
                 "putts": 1, "gimme": false, "conceded": false,
                 "fairwayInRegulation": "Fairway", "greenInRegulation": "Made" } ] }`, func() any { return new(HoleCompleted) }},
	{"turn.changed", `{ "matchId": "match-123", "previousPlayerId": 2, "currentPlayerId": 1,
  "holeNumber": 7, "reason": "next_player" }`, func() any { return new(TurnChanged) }},
	{"phase.changed", `{ "matchId": "match-123", "previous": "ResolveShot", "current": "AwaitShot" }`, func() any { return new(PhaseChanged) }},
	{"player.left", `{ "playerId": 3 }`, func() any { return new(PlayerLeft) }},
	{"player.changed", `{ "playerId": 1, "current": { }, "reason": "handedness_changed" }`, func() any { return new(PlayerChanged) }},
	{"player.club_changed", `{ "playerId": 1, "shotId": "shot-42",
  "previous": "Iron7", "current": "Iron8",
  "previousClubId": "9b1c0000-0000-0000-0000-000000000001",
  "currentClubId": "9b1c0000-0000-0000-0000-000000000002",
  "reason": "user_selected" }`, func() any { return new(ClubChanged) }},
	{"player.aim_changed", `{ "playerId": 1, "shotId": "shot-42",
  "previous": [418.0, 90.0, 4.1], "current": [420.0, 91.0, 4.1], "reason": "api_command" }`, func() any { return new(AimChanged) }},
	{"player.bag_changed", `{ "playerId": 1, "bag": [ { "clubId": "3f2a", "type": "Driver", "name": "Driver" } ] }`, func() any { return new(BagChanged) }},
	{"shot.initialized", `{ "shotId": "shot-42", "matchId": "match-123", "playerId": 1,
  "holeNumber": 7, "strokeNumber": 2,
  "ballLocation": [141.0, 92.7, 3.9], "club": "Iron7",
  "clubId": "9b1c0000-0000-0000-0000-000000000001",
  "distanceToHoleM": 152.0, "replacesShotId": null }`, func() any { return new(ShotInitialized) }},
	{"shot.launched", `{ "shotId": "shot-42", "playerId": 1,
  "ballSpeedMs": 61.2, "launchAngleDeg": 18.4, "directionDeg": -1.5,
  "backSpinRpm": 5200, "sideSpinRpm": -240, "powerPct": 90, "spinPct": 70,
  "measured":  { "ballSpeedMs": 64.1, "launchAngleDeg": 17.9, "directionDeg": -1.5,
               "totalSpinRpm": 6100, "spinAxisDeg": -2.6, "backSpinRpm": 6094, "sideSpinRpm": -277 },
  "club":      { "headSpeedMs": 38.2, "smashFactor": 1.41, "attackAngleDeg": -3.1,
               "pathDeg": 1.2, "faceAngleDeg": -0.4, "dynamicLoftDeg": 21.5,
               "impactPointXMm": 6.5, "impactPointYMm": -3.0 },
  "projected": { "carryM": 151.3, "apexM": 27.0, "offlineM": -3.8, "curveM": 0.2,
               "descentAngleDeg": 46.1 } }`, func() any { return new(ShotLaunched) }},
	{"shot.impact", `{ "shotId": "shot-42", "playerId": 1, "kind": "ground", "surface": "Concrete", "bounced": true }`, func() any { return new(ShotImpact) }},
	{"shot.completed", `{ "shotId": "shot-42", "matchId": "match-123", "playerId": 1,
  "holeNumber": 7, "strokeNumber": 2,
  "outcome": "Green", "penaltyStrokes": 0, "isPutt": false,
  "carryM": 138.4, "totalM": 145.1, "apexM": 24.6,
  "startDistToHoleM": 152.0, "endDistToHoleM": 7.4,
  "start": [12.4, 88.1, 3.2], "end": [141.0, 92.7, 3.9],
  "lie": "Green", "holeStrokes": 2, "offlineM": 1.5, "descentAngleDeg": 45.0, "concededStrokes": 0,
  "measured": null, "club": null }`, func() any { return new(ShotCompleted) }},
	{"shot.cancelled", `{ "shotId": "shot-42", "playerId": 1, "reason": "discarded" }`, func() any { return new(ShotCancelled) }},
	{"shot.replayed", `{ "shotId": "shot-51", "replacesShotId": "shot-42", "playerId": 1, "reason": "mulligan" }`, func() any { return new(ShotReplayed) }},
	{"replay.started", `{ "matchId": "match-123", "shotId": "shot-42", "playerId": 1, "holeNumber": 7, "strokeNumber": 2 }`, func() any { return new(Replay) }},
	{"lie.changed", `{ "shotId": "shot-42", "playerId": 1,
  "surface": "Fairway", "normalWorld": [0.02, -0.05, 0.998],
  "slopeUpDownDeg": 1.2, "slopeLeftRightDeg": -0.4, "slopeFrame": "target_line",
  "reason": "ball_at_rest",
  "powerMinPct": 85, "powerMaxPct": 95, "spinMinPct": 60, "spinMaxPct": 80,
  "elevationToAimM": 3.2, "elevationToPinM": -1.4 }`, func() any { return new(LieChanged) }},
	{"ruling.required", `{ "rulingId": "ruling-9", "shotId": "shot-42", "playerId": 1,
  "outcome": "Water", "reason": "Shot finished in a hazard; relief has been taken",
  "allowedActions": ["AcceptShot", "TakeDrop"], "blocksPlay": false }`, func() any { return new(Ruling) }},
	{"ruling.resolved", `{ "rulingId": "ruling-9", "shotId": "shot-42", "playerId": 1,
  "outcome": "Water", "selectedAction": "TakeDrop",
  "penaltyStrokes": 1, "dropLocation": [130.2, 90.4, 3.8], "resolved": true }`, func() any { return new(RulingResolved) }},
	{"score.updated", `{ "matchId": "match-123", "shotId": "shot-42",
  "holeNumber": 7, "playerId": 1, "teamIndex": null,
  "holeStrokes": 3, "totalStrokes": 32, "grossToPar": -1, "netToPar": -2,
  "holeResult": "Birdie", "holedOut": true, "final": true, "reason": "hole_completed",
  "putts": 1, "gimme": false, "conceded": false,
  "fairwayInRegulation": "Fairway", "greenInRegulation": "Made" }`, func() any { return new(ScoreUpdated) }},
	{"session.mode_changed", `{ "matchId": null, "mode": "Training", "drill": "Ladder" }`, func() any { return new(SessionModeChanged) }},
	{"match.settings_changed", `{ "matchId": "match-123", "settings": {
  "format": "Stroke", "scoringModel": "Stroke", "teamStructure": "Individual", "holes": [1, 2],
  "pinSet": "Sunday", "defaultTee": "Standard",
  "conditions": { "weather": "Clear", "wind": "ModerateBreeze",
                "windSpeedMs": 4.6, "windTowardDeg": 225.0,
                "greenSpeedStimp": 10.5, "greenFirmness": "Normal", "greenFirmnessLevel": null,
                "fairwayFirmness": "Normal", "fairwayFirmnessLevel": null, "elevationM": 12.0 },
  "putting":    { "mode": "SimPutting", "gimme": true, "gimmeRadiusM": 1.5,
                "onePuttRadiusM": null, "twoPuttRadiusM": null },
  "teams": [ { "teamIndex": 0, "name": "Team Red",  "color": "#D32F2F", "colorName": "Red" },
             { "teamIndex": 1, "name": "Team Blue", "color": "#1976D2", "colorName": "Blue" } ],
  "mulligans": null, "concede": null, "wagers": null, "stableford": null, "matchPlay": null,
  "scramble": null, "shamble": null, "alternateShot": null, "tournament": null } }`, func() any { return new(SettingsChanged) }},
	{"wagers.updated", `{ "matchId": "match-123", "changedHoles": [2], "wagers": ` + specWagers + ` }`, func() any { return new(WagersUpdated) }},
	{"launch_monitor.armed", `{ "name": "Square Omni", "connection": "Connected", "connected": true,
                   "readyState": "BallDetected", "ballDetection": true, "ballDetected": true, "armed": true }`, func() any { return new(LaunchMonitor) }},
	{"player.joined", specPlayer, func() any { return new(SnapshotPlayer) }},
	{"command response", `{ "playerId": 1, "club": "Iron7", "clubId": "9b1c", "aim": [420.0, 91.0, 4.1], "deltaDeg": 5 }`, func() any { return new(CommandResult) }},
	{"rate_limited error", `{ "code": "rate_limited", "message": "Slow down.", "retryAfterMs": 50, "blockers": [] }`, func() any { return new(apiError) }},
}

const specPlayer = `{ "playerId": 1, "profileId": "p-77c1", "name": "Joe", "handedness": "RH",
  "isLocal": true, "teamIndex": 0, "handicap": 8.0, "totalStrokes": 31, "toPar": 2, "finished": false,
  "hole": { "strokes": 2, "putts": 0, "holedOut": false, "onGreen": true, "handicapStrokes": 1,
            "gimme": false, "conceded": false },
  "ball": [141.0, 92.7, 3.9], "aim": [420.0, 91.0, 4.1], "club": "Iron7",
  "clubId": "9b1c0000-0000-0000-0000-000000000001", "lie": "Green", "distanceToHoleM": 7.4,
  "bag": [ { "clubId": "3f2a0000-0000-0000-0000-000000000002", "type": "Driver", "name": "Driver" } ],
  "tee": "Standard", "color": "#D32F2F", "colorName": "Red" }`

const specWagers = `{ "enabled": true,
  "skins": { "atStake": 2,
             "totals": [ { "playerId": 1, "teamIndex": null, "skins": 3, "rank": 1 },
                         { "playerId": 2, "teamIndex": null, "skins": 0, "rank": 2 } ] },
  "holes": [ { "holeNumber": 1,
               "skins": { "winnerPlayerId": 1, "winnerTeamIndex": null, "awarded": 3, "carried": false },
               "nearestThePin": null,
               "longestDrive": { "playerId": 1, "distanceM": 251.4 },
               "longestDriveAnyLie": { "playerId": 2, "distanceM": 263.0 } },
             { "holeNumber": 2,
               "skins": { "winnerPlayerId": null, "winnerTeamIndex": null, "awarded": 0, "carried": true },
               "nearestThePin": { "playerId": 2, "distanceM": 1.52 },
               "longestDrive": null, "longestDriveAnyLie": null } ],
  "leaders": { "nearestThePinPar3": { "playerId": 2, "distanceM": 1.52, "holeNumber": 2 },
               "nearestThePinPar4": null, "nearestThePinPar5": null,
               "longestDrive": { "playerId": 1, "distanceM": 251.4, "holeNumber": 1 },
               "longestDriveAnyLie": { "playerId": 2, "distanceM": 263.0, "holeNumber": 1 } } }`

// specSnapshot is the spec's snapshot example with every 1.1 section added.
var specSnapshot = map[string]string{
	"session": `{ "apiVersion": 1, "apiMinorVersion": 1, "mode": "Round", "drill": null, "matchId": "match-123",
               "phase": "AwaitShot", "isTeamGame": false, "scoringModel": "Stroke", "matchActive": true, "paused": false }`,
	"launchMonitor": `{ "name": null, "connection": "Disconnected", "connected": false, "readyState": "NotReady",
               "ballDetection": false, "ballDetected": null, "armed": false }`,
	"course": `{ "courseId": "StAndrews", "displayName": "St Andrews", "holeCount": 18, "totalPar": 72, "roundPar": 36,
               "holes": [ { "number": 1, "par": 4, "strokeIndex": 11, "inPlay": true,
                            "yardages": [ { "tee": "Championship", "yards": 376 } ] } ] }`,
	"hole":    `{ "number": 7, "par": 4, "strokeIndex": 3, "yards": 410, "pin": [420.0, 91.0, 4.1] }`,
	"turn":    `{ "activeShooterId": 1, "remainingPlayerIds": [1, 2] }`,
	"players": `[` + specPlayer + `]`,
	"scorecard": `[ { "playerId": 1,
                 "holes": [ { "holeNumber": 1, "par": 4, "strokes": 5, "netStrokes": 4,
                              "putts": 2, "gimme": true, "autoPuttStrokes": 0,
                              "conceded": false, "holedOut": true,
                              "fairwayInRegulation": "Left", "greenInRegulation": "Made" } ] } ]`,
	"wagers":    specWagers,
	"shot":      `{ "shotId": "shot-42", "playerId": 1, "holeNumber": 7, "strokeNumber": 2, "state": "AwaitingLaunch" }`,
	"readiness": `{ "shotId": "shot-42", "playerId": 1, "ready": true, "controllable": true, "allowedCommands": ["club.set"], "blockers": [] }`,
	"lie": `{ "surface": "Green", "normalWorld": [0.02, -0.05, 0.998], "slopeUpDownDeg": 1.2,
               "slopeLeftRightDeg": -0.4, "slopeFrame": "target_line",
               "powerMinPct": 85, "powerMaxPct": 95, "spinMinPct": 60, "spinMaxPct": 80,
               "elevationToAimM": 3.2, "elevationToPinM": -1.4 }`,
	"ruling":   `{ "rulingId": "ruling-9", "shotId": "shot-42", "playerId": 1, "outcome": "Water", "reason": "r", "allowedActions": ["AcceptShot"], "blocksPlay": false }`,
	"settings": `null`,
}

func strict(t *testing.T, name, js string, v any) {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader([]byte(js)))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		t.Errorf("%s: %v", name, err)
	}
}

func TestSpecExamplesFullyCaptured(t *testing.T) {
	for _, ex := range specExamples {
		strict(t, ex.name, ex.json, ex.into())
	}
	sectionTypes := map[string]any{
		"session": new(Session), "launchMonitor": new(LaunchMonitor), "course": new(Course), "hole": new(Hole),
		"turn": new(Turn), "players": new([]SnapshotPlayer), "scorecard": new([]PlayerScorecard),
		"wagers": new(Wagers), "shot": new(ShotState), "readiness": new(Readiness), "lie": new(Lie),
		"ruling": new(Ruling), "settings": new(Settings),
	}
	for k, js := range specSnapshot {
		strict(t, "snapshot."+k, js, sectionTypes[k])
	}
}

func snapshotJSON() []byte {
	var b bytes.Buffer
	b.WriteString("{")
	first := true
	for k, v := range specSnapshot {
		if !first {
			b.WriteString(",")
		}
		first = false
		b.WriteString(`"` + k + `":` + v)
	}
	b.WriteString("}")
	return b.Bytes()
}

func TestSnapshotDecodesEverySection(t *testing.T) {
	var s Snapshot
	if err := json.Unmarshal(snapshotJSON(), &s); err != nil || len(s.DecodeErrors) > 0 {
		t.Fatalf("decode: %v %v", err, s.DecodeErrors)
	}
	switch {
	case s.Course.RoundPar != 36 || len(s.Course.Holes) != 1:
		t.Errorf("course table: %+v", s.Course)
	case len(s.Scorecard) != 1 || *s.Scorecard[0].Holes[0].GreenInRegulation != "Made":
		t.Errorf("scorecard: %+v", s.Scorecard)
	case s.Wagers == nil || s.Wagers.Leaders.LongestDrive.DistanceM != 251.4 || s.Wagers.Skins.AtStake != 2:
		t.Errorf("wagers: %+v", s.Wagers)
	case s.Shot == nil || s.Shot.State != "AwaitingLaunch":
		t.Errorf("shot: %+v", s.Shot)
	case s.Ruling == nil || s.Ruling.RulingID != "ruling-9":
		t.Errorf("ruling: %+v", s.Ruling)
	case *s.Players[0].Tee != "Standard" || *s.Players[0].Color != "#D32F2F":
		t.Errorf("player tee/colour: %+v", s.Players[0])
	}
	if y, ok := s.Course.Holes[0].Yards("Championship"); !ok || y != 376 {
		t.Errorf("CourseHole.Yards = %d %v", y, ok)
	}
	if s.Session.DrillName() != "" {
		t.Errorf("no drill: %q", s.Session.DrillName())
	}
}

// A field whose type a future build changes costs only that field, not the snapshot.
func TestSnapshotSurvivesAChangedField(t *testing.T) {
	js := []byte(`{"session": {"matchId": "m", "phase": 7, "matchActive": true},
		"course": {"courseId": "c", "holeCount": "eighteen"}, "hole": {"number": 3, "par": 4}}`)
	var s Snapshot
	if err := json.Unmarshal(js, &s); err != nil {
		t.Fatal(err)
	}
	if s.Session == nil || !s.Session.MatchActive || s.Hole == nil || s.Hole.Number != 3 || s.Course == nil || s.Course.CourseID != "c" {
		t.Fatalf("lost data: %+v %+v %+v", s.Session, s.Course, s.Hole)
	}
	if s.DecodeErrors["session"] == nil || s.DecodeErrors["course"] == nil || s.DecodeErrors["hole"] != nil {
		t.Fatalf("DecodeErrors = %v", s.DecodeErrors)
	}
}

func TestDecodeEvent(t *testing.T) {
	e := Event{Name: EventScoreUpdated, Data: json.RawMessage(`{"playerId": 2, "holeStrokes": "x", "totalStrokes": 40, "putts": 2}`)}
	v, ok, err := DecodeEvent[ScoreUpdated](e)
	if !ok || err == nil || v.PlayerID != 2 || v.TotalStrokes != 40 || *v.Putts != 2 {
		t.Fatalf("lenient decode: %+v %v %v", v, ok, err)
	}
	if _, ok, _ := DecodeEvent[ScoreUpdated](Event{Data: json.RawMessage(`[`)}); ok {
		t.Fatal("broken JSON decoded as ok")
	}
	d, _, _ := DecodeEvent[SessionModeChanged](Event{Data: json.RawMessage(`{"mode":"Training","drill":"Ladder"}`)})
	if *d.Drill != "Ladder" {
		t.Fatalf("drill %+v", d)
	}
}
