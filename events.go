package accessory

import (
	"encoding/json"
	"errors"
)

// Event names, exactly as Pureplay sends them (hello.capabilities.events). Subscriptions also
// accept a trailing family wildcard such as "shot.*".
const (
	EventStateSnapshot           = "state.snapshot"
	EventContextInvalidated      = "context.invalidated"
	EventSessionModeChanged      = "session.mode_changed" // API 1.1
	EventLaunchMonitorConnected  = "launch_monitor.connected"
	EventLaunchMonitorDisconnect = "launch_monitor.disconnected"
	EventLaunchMonitorReady      = "launch_monitor.ready_changed"
	EventLaunchMonitorArmed      = "launch_monitor.armed"
	EventLaunchMonitorDisarmed   = "launch_monitor.disarmed"
	EventMatchStarted            = "match.started"
	EventMatchEnded              = "match.ended"
	EventMatchPaused             = "match.paused"
	EventMatchResumed            = "match.resumed"
	EventMatchSettingsChanged    = "match.settings_changed" // API 1.1
	EventWagersUpdated           = "wagers.updated"         // API 1.1
	EventHoleStarted             = "hole.started"
	EventHoleCompleted           = "hole.completed"
	EventTurnChanged             = "turn.changed"
	EventPhaseChanged            = "phase.changed"
	EventPlayerJoined            = "player.joined"
	EventPlayerLeft              = "player.left"
	EventPlayerChanged           = "player.changed"
	EventPlayerClubChanged       = "player.club_changed"
	EventPlayerAimChanged        = "player.aim_changed"
	EventPlayerBagChanged        = "player.bag_changed"
	EventShotInitialized         = "shot.initialized"
	EventShotLaunched            = "shot.launched"
	EventShotImpact              = "shot.impact" // API 1.1
	EventShotCompleted           = "shot.completed"
	EventShotCancelled           = "shot.cancelled"
	EventShotReplayed            = "shot.replayed"
	EventShotReadyChanged        = "shot.ready_changed"
	EventReplayStarted           = "replay.started" // API 1.1
	EventReplayEnded             = "replay.ended"   // API 1.1
	EventLieChanged              = "lie.changed"
	EventRulingRequired          = "ruling.required"
	EventRulingResolved          = "ruling.resolved"
	EventScoreUpdated            = "score.updated"
)

// DecodeEvent decodes an event's payload into T, e.g. DecodeEvent[ScoreUpdated](e). Like the
// client itself it is lenient: a field whose JSON type doesn't match is skipped and the rest is
// still filled in, so a newer Pureplay build changing one field doesn't lose the whole event. The
// error is still returned so it can be logged; ok is false only when nothing could be decoded.
func DecodeEvent[T any](e Event) (v T, ok bool, err error) {
	err = json.Unmarshal(e.Data, &v)
	return v, lenient(err), err
}

// lenient reports whether a decode produced something usable: no error, or only type mismatches
// on individual fields (which encoding/json skips while filling in the rest).
func lenient(err error) bool {
	var te *json.UnmarshalTypeError
	return err == nil || errors.As(err, &te)
}

// decode is the lenient json.Unmarshal the tracker uses.
func decode(raw json.RawMessage, v any) bool { return lenient(json.Unmarshal(raw, v)) }

// MatchStarted is "match.started", sent once when a round starts (not to a client that connects
// mid-round: its snapshot has the same data). From API 1.1 it carries the course table and the
// round's settings.
type MatchStarted struct {
	MatchID      string       `json:"matchId"`
	CourseID     string       `json:"courseId"`
	CourseName   string       `json:"courseName"`
	HoleCount    int          `json:"holeCount"`
	TotalPar     int          `json:"totalPar"`
	RoundPar     int          `json:"roundPar"` // API 1.1: par of the holes in play
	Holes        []CourseHole `json:"holes"`    // API 1.1
	ScoringModel *string      `json:"scoringModel"`
	IsTeamGame   bool         `json:"isTeamGame"`
	PlayerIDs    []int        `json:"playerIds"`
	Settings     *Settings    `json:"settings"` // API 1.1
}

// MatchEnded is "match.ended". Reason is completed or abandoned.
type MatchEnded struct {
	MatchID   string     `json:"matchId"`
	Reason    string     `json:"reason"`
	Standings []Standing `json:"standings"`
}

// Standing is one player's final place. Rank is nil when the round was abandoned before it was
// scored; ToPar is nil unless the scoring model is Stroke.
type Standing struct {
	PlayerID     int  `json:"playerId"`
	Rank         *int `json:"rank"`
	TotalStrokes int  `json:"totalStrokes"`
	ToPar        *int `json:"toPar"`
}

// MatchRef is the payload of "match.paused" and "match.resumed".
type MatchRef struct {
	MatchID string `json:"matchId"`
}

// SettingsChanged is "match.settings_changed" (API 1.1): the round's settings, whole.
type SettingsChanged struct {
	MatchID  *string   `json:"matchId"`
	Settings *Settings `json:"settings"`
}

// ContextInvalidated is "context.invalidated": shot, lie and player context can no longer be
// trusted. Reason is loading, reset or ended. Hardware should go to a safe neutral state.
type ContextInvalidated struct {
	Reason  string  `json:"reason"`
	MatchID *string `json:"matchId"`
}

// SessionModeChanged is "session.mode_changed" (API 1.1). Mode is Round, CoursePractice,
// DrivingRange or Training (nil in the menu); Drill names the Training Center drill, else nil.
type SessionModeChanged struct {
	MatchID *string `json:"matchId"`
	Mode    *string `json:"mode"`
	Drill   *string `json:"drill"`
}

// HoleStarted is "hole.started". Yards is from the tee all players share (nil when they are on
// different tees); read Hole.Yards from the snapshot for the active player's tee. Pin is restricted
// to approved apps (nil otherwise).
type HoleStarted struct {
	MatchID     string `json:"matchId"`
	HoleNumber  int    `json:"holeNumber"`
	Par         int    `json:"par"`
	StrokeIndex int    `json:"strokeIndex"`
	Yards       *int   `json:"yards"`
	Pin         *Vec3  `json:"pin"`
	PlayerIDs   []int  `json:"playerIds"`
}

// HoleCompleted is "hole.completed" (not sent on a machine that joined someone else's round).
type HoleCompleted struct {
	MatchID    string       `json:"matchId"`
	HoleNumber int          `json:"holeNumber"`
	Results    []HoleResult `json:"results"`
}

// HoleResult is one player's row in hole.completed.
type HoleResult struct {
	PlayerID    int     `json:"playerId"`
	HoleStrokes int     `json:"holeStrokes"`
	GrossToPar  *int    `json:"grossToPar"`
	NetToPar    *int    `json:"netToPar"`   // nil in match play
	HoleResult  *string `json:"holeResult"` // Eagle, Birdie, Par, Bogey, DoubleBogey (clamped)
	HoledOut    bool    `json:"holedOut"`
	ScoreDetail
}

// ScoreDetail is the API 1.1 per-hole detail shared by hole.completed results and score.updated.
// In Scramble, Shamble and Alternate Shot the pointer fields are nil (the row is the team's).
type ScoreDetail struct {
	Conceded            bool    `json:"conceded"` // the hole ended without the ball in the cup
	Putts               *int    `json:"putts"`    // including a gimme's stroke and auto-putts
	Gimme               *bool   `json:"gimme"`
	FairwayInRegulation *string `json:"fairwayInRegulation"` // Fairway, Left, Right, NotApplicable
	GreenInRegulation   *string `json:"greenInRegulation"`   // Made, Long, Short, Left, Right, NotApplicable
}

// TurnChanged is "turn.changed". Reason is new_hole or next_player; PreviousPlayerID is nil for
// the first turn of a round.
type TurnChanged struct {
	MatchID          string `json:"matchId"`
	PreviousPlayerID *int   `json:"previousPlayerId"`
	CurrentPlayerID  *int   `json:"currentPlayerId"`
	HoleNumber       int    `json:"holeNumber"`
	Reason           string `json:"reason"`
}

// PhaseChanged is "phase.changed". Phases: InitMatch, InitHole, TurnSelect, AwaitShot,
// ResolveShot, HoleScoring, MatchEnd. Prefer readiness for deciding whether to act.
type PhaseChanged struct {
	MatchID  *string `json:"matchId"`
	Previous string  `json:"previous"`
	Current  string  `json:"current"`
}

// PlayerChanged is "player.changed": a player's identity changed. Reason is name_changed,
// team_changed, handicap_changed, local_changed, finished_changed, handedness_changed or
// profile_changed. ("player.joined" carries a SnapshotPlayer.)
type PlayerChanged struct {
	PlayerID int            `json:"playerId"`
	Current  SnapshotPlayer `json:"current"`
	Reason   string         `json:"reason"`
}

// PlayerLeft is "player.left".
type PlayerLeft struct {
	PlayerID int `json:"playerId"`
}

// ShotInitialized is "shot.initialized": a shot is set up with a stable ShotID. Club and ClubID
// are nil for a player on another machine; BallLocation is restricted to approved apps.
type ShotInitialized struct {
	ShotID          string   `json:"shotId"`
	MatchID         string   `json:"matchId"`
	PlayerID        int      `json:"playerId"`
	HoleNumber      int      `json:"holeNumber"`
	StrokeNumber    int      `json:"strokeNumber"`
	BallLocation    *Vec3    `json:"ballLocation"`
	Club            *string  `json:"club"`
	ClubID          *string  `json:"clubId"`
	DistanceToHoleM *float64 `json:"distanceToHoleM"`
	ReplacesShotID  *string  `json:"replacesShotId"` // a mulligan or re-hit
}

// ShotCancelled is "shot.cancelled". Reason is discarded (a played shot the game dropped) or
// superseded (set up but never played).
type ShotCancelled struct {
	ShotID   string `json:"shotId"`
	PlayerID int    `json:"playerId"`
	Reason   string `json:"reason"`
}

// ShotReplayed is "shot.replayed": a shot played again. Reason is mulligan or rehit. Don't count
// its cost yourself; read the score.updated that follows. (A replay shown on screen is Replay.)
type ShotReplayed struct {
	ShotID         string `json:"shotId"`
	ReplacesShotID string `json:"replacesShotId"`
	PlayerID       int    `json:"playerId"`
	Reason         string `json:"reason"`
}

// Replay is "replay.started" and "replay.ended" (API 1.1): a shot replay shown on the connected
// machine. replay.ended carries MatchID, ShotID and PlayerID only. A saved replay from another
// round carries a ShotID you won't have seen.
type Replay struct {
	MatchID      *string `json:"matchId"`
	ShotID       string  `json:"shotId"`
	PlayerID     int     `json:"playerId"`
	HoleNumber   int     `json:"holeNumber"`
	StrokeNumber int     `json:"strokeNumber"`
}

// RulingResolved is "ruling.resolved". SelectedAction is AcceptShot, RehitWithPenalty, TakeDrop,
// ConcedeHole, ApplyGimme, Discard or Mulligan. When a ruling is withdrawn rather than answered,
// Resolved is false, SelectedAction and DropLocation are nil and PenaltyStrokes is 0.
// ("ruling.required" carries a Ruling.)
type RulingResolved struct {
	RulingID       string  `json:"rulingId"`
	ShotID         *string `json:"shotId"`
	PlayerID       *int    `json:"playerId"`
	Outcome        *string `json:"outcome"`
	SelectedAction *string `json:"selectedAction"`
	PenaltyStrokes int     `json:"penaltyStrokes"`
	DropLocation   *Vec3   `json:"dropLocation"` // restricted to approved apps
	Resolved       bool    `json:"resolved"`
}

// ScoreUpdated is "score.updated": Pureplay's interpreted score for one player (one event per
// player in team games too). Reason is shot_completed, ruling_resolved, hole_completed or
// corrected; Final is true only with hole_completed (until then a mulligan can undo a hole-out).
// GrossToPar, NetToPar and HoleResult are nil before the player's first stroke on the hole.
type ScoreUpdated struct {
	MatchID      string  `json:"matchId"`
	ShotID       *string `json:"shotId"`
	HoleNumber   int     `json:"holeNumber"`
	PlayerID     int     `json:"playerId"`
	TeamIndex    *int    `json:"teamIndex"`
	HoleStrokes  int     `json:"holeStrokes"`
	TotalStrokes int     `json:"totalStrokes"` // gross, over finished holes
	GrossToPar   *int    `json:"grossToPar"`
	NetToPar     *int    `json:"netToPar"`
	HoleResult   *string `json:"holeResult"`
	HoledOut     bool    `json:"holedOut"`
	Final        bool    `json:"final"`
	Reason       string  `json:"reason"`
	ScoreDetail
}

// WagersUpdated is "wagers.updated" (API 1.1): the whole wagers section. ChangedHoles lists holes
// whose own result changed (empty when only totals or leaders moved).
type WagersUpdated struct {
	MatchID      string  `json:"matchId"`
	ChangedHoles []int   `json:"changedHoles"`
	Wagers       *Wagers `json:"wagers"`
}
