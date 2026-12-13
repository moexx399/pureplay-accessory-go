package accessory

import (
	"encoding/json"
	"strings"
)

// ProtocolVersion is the Pureplay Accessory API version this package speaks.
const ProtocolVersion = 1

// DefaultURL is where Pureplay listens when "Allow apps from" is set to This PC.
const DefaultURL = "ws://127.0.0.1:9770/"

// Close codes Pureplay uses (docs/protocol.md, Connection close codes).
const (
	CloseUnauthorised = 4401 // token rejected, or the player removed this app
	CloseForbidden    = 4403 // denied at the prompt, or "Ask about new apps" is off
	ClosePairTimeout  = 4408 // nobody approved the request in time
	CloseRateLimited  = 4429 // too many attempts or connections
)

// Commands the API knows (hello.capabilities.commands).
const (
	CmdAimNudge  = "aim.nudge"
	CmdAimSet    = "aim.set"
	CmdAimReset  = "aim.reset"
	CmdClubSet   = "club.set"
	CmdClubNext  = "club.next"
	CmdClubPrev  = "club.prev"
	CmdClubReset = "club.reset"
)

// Vec3 is a world position in metres: Unreal Engine axes, x forward, y right, z up.
type Vec3 = [3]float64

// BagClub is one club in a player's active bag.
type BagClub struct {
	ClubID string `json:"clubId"`
	Type   string `json:"type"` // Driver, Wood2..9, Hybrid2..9, Iron1..9, PitchingWedge, GapWedge, SandWedge, LobWedge, Putter
	Name   string `json:"name"` // as the player sees it, e.g. "Modern 52° Wedge"
}

// Hello is the first message on every connection, before pairing.
type Hello struct {
	Protocol         string       `json:"protocol"` // "ppaccessory"
	Version          int          `json:"version"`
	MinorVersion     int          `json:"minorVersion"` // 1 from API 1.1; absent (0) on older builds
	Game             string       `json:"game"`
	Paired           bool         `json:"paired"`           // always false: hello arrives before pairing
	ServerInstanceID string       `json:"serverInstanceId"` // changes when Pureplay restarts
	ConnectionID     string       `json:"connectionId"`
	GameVersion      string       `json:"gameVersion"`
	Capabilities     Capabilities `json:"capabilities"`
}

// Capabilities lists exactly what a Pureplay build supports: an event that isn't listed is never
// sent. Use it to degrade gracefully on older or newer builds.
type Capabilities struct {
	Events           []string `json:"events"`
	Commands         []string `json:"commands"`
	SnapshotSections []string `json:"snapshotSections"`
}

// has matches name against list the way a subscription filter does: exact, or a trailing family
// wildcard ("shot.*"), ignoring case.
func (Capabilities) has(list []string, name string) bool {
	name = strings.ToLower(name)
	family, wild := strings.CutSuffix(name, "*")
	for _, v := range list {
		v = strings.ToLower(v)
		if v == name || (wild && strings.HasPrefix(v, family)) {
			return true
		}
	}
	return false
}

func (c Capabilities) clone() Capabilities {
	return Capabilities{append([]string(nil), c.Events...), append([]string(nil), c.Commands...),
		append([]string(nil), c.SnapshotSections...)}
}

// Readiness says whether the game is waiting for a shot and whether apps may steer it.
type Readiness struct {
	ShotID          *string  `json:"shotId"`
	PlayerID        *int     `json:"playerId"`
	Ready           bool     `json:"ready"`
	Controllable    bool     `json:"controllable"`
	AllowedCommands []string `json:"allowedCommands"`
	Blockers        []string `json:"blockers"` // not_in_play, interrupted, not_your_turn, shot_in_progress, awaiting_decision, controls_disabled
}

// Allows reports whether the game accepts a command right now.
func (r *Readiness) Allows(cmd string) bool {
	if r == nil {
		return false
	}
	for _, c := range r.AllowedCommands {
		if c == cmd {
			return true
		}
	}
	return false
}

// Session is the snapshot's session section.
type Session struct {
	APIVersion      int `json:"apiVersion"`
	APIMinorVersion int `json:"apiMinorVersion"` // 1 and later send Mode and Drill
	// Mode is what the player is doing, e.g. "DrivingRange" (sent from API 1.1, late November 2026
	// builds). Empty on older builds.
	Mode         string          `json:"mode"`
	Drill        json.RawMessage `json:"drill"` // the practice drill, when one is running (null otherwise); see DrillName
	MatchID      *string         `json:"matchId"`
	Phase        string          `json:"phase"`
	IsTeamGame   bool            `json:"isTeamGame"`
	ScoringModel *string         `json:"scoringModel"`
	MatchActive  bool            `json:"matchActive"`
	Paused       bool            `json:"paused"`
}

// DrillName is the Training Center drill (Target, ShotShaping, Ladder, WedgeMatrix, BagMapping,
// FreePractice), or "" when none is running.
func (s *Session) DrillName() string {
	var d string
	if s == nil || json.Unmarshal(s.Drill, &d) != nil {
		return ""
	}
	return d
}

// Course is the snapshot's course section. Practice areas report HoleCount 0.
type Course struct {
	CourseID    string `json:"courseId"`
	DisplayName string `json:"displayName"`
	HoleCount   int    `json:"holeCount"`
	TotalPar    int    `json:"totalPar"` // the whole course at its own par
	// API 1.1. RoundPar is the round being played: only the holes in play, each at the par this
	// round plays it. Use it for a scoreboard, TotalPar to describe the course.
	RoundPar int          `json:"roundPar"`
	Holes    []CourseHole `json:"holes"` // one per hole of the course; don't assume 18
}

// CourseHole is one hole of the course table (API 1.1). Par is the round's par for it.
type CourseHole struct {
	Number      int          `json:"number"`
	Par         int          `json:"par"`
	StrokeIndex int          `json:"strokeIndex"`
	InPlay      bool         `json:"inPlay"`
	Yardages    []TeeYardage `json:"yardages"`
}

// Yards returns the hole's yardage from a tee (a player's Tee), or false when it has none.
func (h CourseHole) Yards(tee string) (int, bool) {
	for _, y := range h.Yardages {
		if y.Tee == tee {
			return y.Yards, true
		}
	}
	return 0, false
}

// TeeYardage is a hole's length in whole yards from one tee.
type TeeYardage struct {
	Tee   string `json:"tee"`
	Yards int    `json:"yards"`
}

// Hole is the current hole.
type Hole struct {
	Number      int   `json:"number"`
	Par         int   `json:"par"`
	StrokeIndex int   `json:"strokeIndex"`
	Yards       *int  `json:"yards"`
	Pin         *Vec3 `json:"pin"`
}

// Turn says who is up.
type Turn struct {
	ActiveShooterID    *int  `json:"activeShooterId"`
	RemainingPlayerIDs []int `json:"remainingPlayerIds"`
}

// PlayerHole is a player's progress on the current hole.
type PlayerHole struct {
	Strokes         int  `json:"strokes"`
	Putts           int  `json:"putts"`
	HoledOut        bool `json:"holedOut"`
	OnGreen         bool `json:"onGreen"`
	HandicapStrokes int  `json:"handicapStrokes"`
	Gimme           bool `json:"gimme"`    // API 1.1: the last putt was given
	Conceded        bool `json:"conceded"` // API 1.1: the hole ended without the ball in the cup
}

// SnapshotPlayer is one player as the snapshot describes them.
type SnapshotPlayer struct {
	PlayerID        int         `json:"playerId"`
	ProfileID       *string     `json:"profileId"`
	Name            string      `json:"name"`
	Handedness      string      `json:"handedness"`
	IsLocal         bool        `json:"isLocal"`
	TeamIndex       *int        `json:"teamIndex"`
	Handicap        *float64    `json:"handicap"`
	TotalStrokes    int         `json:"totalStrokes"`
	ToPar           int         `json:"toPar"`
	Finished        bool        `json:"finished"`
	Hole            *PlayerHole `json:"hole"`
	Ball            *Vec3       `json:"ball"`
	Aim             *Vec3       `json:"aim"` // nil when Pureplay hides the aim marker
	Club            *string     `json:"club"`
	ClubID          *string     `json:"clubId"`
	Lie             *string     `json:"lie"`
	DistanceToHoleM *float64    `json:"distanceToHoleM"`
	Bag             []BagClub   `json:"bag"`
	// API 1.1. Tee is the player's tee (a key into CourseHole.Yardages). Color is the team or
	// player colour as "#RRGGBB"; ColorName is the game's word for it in the game's language
	// (display it, match on Color), nil when it has none.
	Tee       *string `json:"tee"`
	Color     *string `json:"color"`
	ColorName *string `json:"colorName"`
}

// Lie is the active player's lie. The slopes are relative to the target line (SlopeFrame
// "target_line"): SlopeUpDownDeg > 0 is uphill toward the target, SlopeLeftRightDeg > 0 means the
// ground rises to the right. Handedness never inverts them. NormalWorld and the slopes are nil while
// the ball is in the air or not yet placed.
type Lie struct {
	Surface           *string  `json:"surface"`
	NormalWorld       *Vec3    `json:"normalWorld"`
	SlopeUpDownDeg    *float64 `json:"slopeUpDownDeg"`
	SlopeLeftRightDeg *float64 `json:"slopeLeftRightDeg"`
	SlopeFrame        string   `json:"slopeFrame"`
	LieEffect
}

// LieEffect is what the lie does to the next shot, sent with the lie from API 1.1. The four
// percentages are the range of a full shot the lie leaves (100 and 100 = no penalty), as Pureplay
// shows it before the swing. The elevations are the aim marker's and the pin's height above the
// ball in metres, uphill positive; nil when there is no pin.
type LieEffect struct {
	PowerMinPct     *float64 `json:"powerMinPct"`
	PowerMaxPct     *float64 `json:"powerMaxPct"`
	SpinMinPct      *float64 `json:"spinMinPct"`
	SpinMaxPct      *float64 `json:"spinMaxPct"`
	ElevationToAimM *float64 `json:"elevationToAimM"`
	ElevationToPinM *float64 `json:"elevationToPinM"`
}

// Conditions is the round's weather and course setup (settings.conditions, API 1.1).
type Conditions struct {
	Weather     string   `json:"weather"`
	Wind        string   `json:"wind"`        // e.g. "ModerateBreeze"
	WindSpeedMs *float64 `json:"windSpeedMs"` // the wind blowing now
	// WindTowardDeg is the compass bearing the wind blows toward (0 = north, 90 = east), not
	// relative to the shot.
	WindTowardDeg   *float64 `json:"windTowardDeg"`
	GreenSpeedStimp *float64 `json:"greenSpeedStimp"`
	GreenFirmness   string   `json:"greenFirmness"`
	FairwayFirmness string   `json:"fairwayFirmness"`
	// GreenFirmnessLevel / FairwayFirmnessLevel: a finer firmness value; the spec shows them as null.
	GreenFirmnessLevel   *float64 `json:"greenFirmnessLevel"`
	FairwayFirmnessLevel *float64 `json:"fairwayFirmnessLevel"`
	ElevationM           *float64 `json:"elevationM"` // the course's altitude
}

// Settings is the round as configured (snapshot "settings", match.started and
// match.settings_changed, API 1.1); nil until a round has been set up.
type Settings struct {
	Format        string      `json:"format"`
	ScoringModel  *string     `json:"scoringModel"` // Stroke, Stableford, MatchPlay
	TeamStructure *string     `json:"teamStructure"`
	Holes         []int       `json:"holes"` // the hole numbers in play
	PinSet        *string     `json:"pinSet"`
	DefaultTee    *string     `json:"defaultTee"`
	Putting       *Putting    `json:"putting"`
	Conditions    *Conditions `json:"conditions"`
	Teams         []Team      `json:"teams"` // empty outside a team game
	// The rule blocks below are named by the spec without their fields, so they are kept as the
	// JSON Pureplay sent; each is null unless it applies to the round.
	Mulligans     json.RawMessage `json:"mulligans"`
	Concede       json.RawMessage `json:"concede"`
	Wagers        json.RawMessage `json:"wagers"` // the stakes; results are in Snapshot.Wagers
	Stableford    json.RawMessage `json:"stableford"`
	MatchPlay     json.RawMessage `json:"matchPlay"`
	Scramble      json.RawMessage `json:"scramble"`
	Shamble       json.RawMessage `json:"shamble"`
	AlternateShot json.RawMessage `json:"alternateShot"`
	Tournament    json.RawMessage `json:"tournament"`
}

// Putting is the round's putting setup (settings.putting, API 1.1).
type Putting struct {
	Mode           string   `json:"mode"` // e.g. "SimPutting"
	Gimme          bool     `json:"gimme"`
	GimmeRadiusM   *float64 `json:"gimmeRadiusM"`
	OnePuttRadiusM *float64 `json:"onePuttRadiusM"`
	TwoPuttRadiusM *float64 `json:"twoPuttRadiusM"`
}

// Team is one team in a team game (settings.teams, API 1.1).
type Team struct {
	TeamIndex int     `json:"teamIndex"`
	Name      string  `json:"name"`
	Color     string  `json:"color"`     // "#RRGGBB"
	ColorName *string `json:"colorName"` // display text in the game's language
}

// ShotState is the snapshot's shot section: the shot waiting to be played or in flight. State is
// AwaitingLaunch while the game waits for it, else Resolving. The section is nil between shots.
type ShotState struct {
	ShotID       string `json:"shotId"`
	PlayerID     int    `json:"playerId"`
	HoleNumber   int    `json:"holeNumber"`
	StrokeNumber int    `json:"strokeNumber"`
	State        string `json:"state"`
}

// Ruling is a decision Pureplay is waiting on (snapshot "ruling" and "ruling.required"). One with
// BlocksPlay adds the awaiting_decision blocker; others are offers the player may ignore by playing
// on. Outcome is why it was raised (Water, Unplayable, Green), nil with PlayerID for a scramble
// team ball selection. AllowedActions: AcceptShot, TakeDrop, Mulligan...
type Ruling struct {
	RulingID       string   `json:"rulingId"`
	ShotID         *string  `json:"shotId"`
	PlayerID       *int     `json:"playerId"`
	Outcome        *string  `json:"outcome"`
	Reason         string   `json:"reason"`
	AllowedActions []string `json:"allowedActions"`
	BlocksPlay     bool     `json:"blocksPlay"`
}

// PlayerScorecard is one player's finished holes (snapshot "scorecard", API 1.1). A hole appears
// when the player finishes it, so len(Holes) is the holes they have played.
type PlayerScorecard struct {
	PlayerID int             `json:"playerId"`
	Holes    []ScorecardHole `json:"holes"`
}

// ScorecardHole is one finished hole. In Scramble, Shamble and Alternate Shot each member's row is
// the team's: Strokes is the team score and the pointer fields are nil.
type ScorecardHole struct {
	HoleNumber          int     `json:"holeNumber"`
	Par                 int     `json:"par"`
	Strokes             int     `json:"strokes"`
	NetStrokes          *int    `json:"netStrokes"`
	Putts               *int    `json:"putts"` // includes a gimme's stroke and auto-putt strokes
	Gimme               *bool   `json:"gimme"`
	AutoPuttStrokes     *int    `json:"autoPuttStrokes"`
	Conceded            bool    `json:"conceded"`
	HoledOut            bool    `json:"holedOut"`
	FairwayInRegulation *string `json:"fairwayInRegulation"` // Fairway, Left, Right, NotApplicable
	GreenInRegulation   *string `json:"greenInRegulation"`   // Made, Long, Short, Left, Right, NotApplicable
}

// Wagers is the side contests (snapshot "wagers" and "wagers.updated", API 1.1), in skins and
// metres, not money: the stakes are in Settings.Wagers. Contests are tracked whether or not
// Enabled (money riding on the round). Skins is nil when the round doesn't play skins.
type Wagers struct {
	Enabled bool          `json:"enabled"`
	Skins   *SkinsSummary `json:"skins"`
	Holes   []WagerHole   `json:"holes"`
	Leaders *WagerLeaders `json:"leaders"`
}

// SkinsSummary: AtStake is what the next undecided hole is worth (one skin plus carries).
type SkinsSummary struct {
	AtStake float64      `json:"atStake"`
	Totals  []SkinsTotal `json:"totals"`
}

// SkinsTotal names a player in individual play and a team (TeamIndex) in a team game.
type SkinsTotal struct {
	PlayerID  *int    `json:"playerId"`
	TeamIndex *int    `json:"teamIndex"`
	Skins     float64 `json:"skins"`
	Rank      *int    `json:"rank"`
}

// WagerHole is one hole's contest results.
type WagerHole struct {
	HoleNumber         int           `json:"holeNumber"`
	Skins              *HoleSkin     `json:"skins"`
	NearestThePin      *ContestEntry `json:"nearestThePin"`
	LongestDrive       *ContestEntry `json:"longestDrive"`       // par 4/5 tee shot at rest in the fairway
	LongestDriveAnyLie *ContestEntry `json:"longestDriveAnyLie"` // any lie in play; a stat only
}

// HoleSkin: won (a winner and Awarded), carried (Carried, no winner), paid out between tied players
// by the carry cap (no winner, Awarded > 0), or tied with carry-overs off (no winner, Awarded 0).
type HoleSkin struct {
	WinnerPlayerID  *int    `json:"winnerPlayerId"`
	WinnerTeamIndex *int    `json:"winnerTeamIndex"`
	Awarded         float64 `json:"awarded"`
	Carried         bool    `json:"carried"`
}

// ContestEntry is a nearest-the-pin or longest-drive holder. HoleNumber is set in WagerLeaders.
type ContestEntry struct {
	PlayerID   int     `json:"playerId"`
	DistanceM  float64 `json:"distanceM"`
	HoleNumber int     `json:"holeNumber,omitempty"`
}

// WagerLeaders are the round's current holders.
type WagerLeaders struct {
	NearestThePinPar3  *ContestEntry `json:"nearestThePinPar3"`
	NearestThePinPar4  *ContestEntry `json:"nearestThePinPar4"`
	NearestThePinPar5  *ContestEntry `json:"nearestThePinPar5"`
	LongestDrive       *ContestEntry `json:"longestDrive"`
	LongestDriveAnyLie *ContestEntry `json:"longestDriveAnyLie"`
}

// LaunchMonitor is the launch monitor as Pureplay sees it (snapshot section "launchMonitor" and the
// launch_monitor.ready_changed / armed / disarmed events, sent by API 1.1 builds).
type LaunchMonitor struct {
	Name          string `json:"name"`       // e.g. "Square Omni"
	Connection    string `json:"connection"` // e.g. "Connected"
	Connected     bool   `json:"connected"`
	ReadyState    string `json:"readyState"`    // NotReady, Ready, BallDetected or Processing
	BallDetection bool   `json:"ballDetection"` // the monitor can tell whether a ball is down
	BallDetected  bool   `json:"ballDetected"`  // false (null on the wire) unless BallDetection
	Armed         bool   `json:"armed"`
}

// BallReady reports that the monitor sees a ball and is armed for the shot.
func (l *LaunchMonitor) BallReady() bool {
	return l != nil && l.Connected && l.BallDetected && l.Armed
}

// Snapshot is the full state (event "state.snapshot"). Sections that don't apply are nil.
type Snapshot struct {
	Session       *Session          `json:"session"`
	LaunchMonitor *LaunchMonitor    `json:"launchMonitor"` // API 1.1
	Settings      *Settings         `json:"settings"`      // API 1.1
	Course        *Course           `json:"course"`
	Hole          *Hole             `json:"hole"`
	Turn          *Turn             `json:"turn"`
	Players       []SnapshotPlayer  `json:"players"`
	Scorecard     []PlayerScorecard `json:"scorecard"` // API 1.1
	Wagers        *Wagers           `json:"wagers"`    // API 1.1
	Shot          *ShotState        `json:"shot"`
	Readiness     *Readiness        `json:"readiness"`
	Lie           *Lie              `json:"lie"`
	Ruling        *Ruling           `json:"ruling"` // the active player's pending ruling, else the first that blocks play

	// DecodeErrors lists sections that didn't fully match this package's types (a newer Pureplay
	// build changing a field, say), by section name. Each section is decoded on its own and
	// leniently, so the rest of the snapshot, and the rest of that section, is still filled in.
	DecodeErrors map[string]error `json:"-"`
}

// UnmarshalJSON decodes each section separately, so one field a newer build changed can't drop
// the whole snapshot.
func (s *Snapshot) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*s = Snapshot{}
	for _, f := range []struct {
		key string
		dst any
	}{
		{"session", &s.Session}, {"launchMonitor", &s.LaunchMonitor}, {"settings", &s.Settings},
		{"course", &s.Course}, {"hole", &s.Hole}, {"turn", &s.Turn}, {"players", &s.Players},
		{"scorecard", &s.Scorecard}, {"wagers", &s.Wagers}, {"shot", &s.Shot},
		{"readiness", &s.Readiness}, {"lie", &s.Lie}, {"ruling", &s.Ruling},
	} {
		v, ok := raw[f.key]
		if !ok {
			continue
		}
		if err := json.Unmarshal(v, f.dst); err != nil {
			if s.DecodeErrors == nil {
				s.DecodeErrors = map[string]error{}
			}
			s.DecodeErrors[f.key] = err
		}
	}
	return nil
}

// Event payloads. The rest are in events.go; DecodeEvent decodes any of them.

// ShotLaunched: the values the ball flew with (after lie penalties), not raw launch monitor data.
type ShotLaunched struct {
	ShotID         string   `json:"shotId"`
	PlayerID       int      `json:"playerId"`
	BallSpeedMs    *float64 `json:"ballSpeedMs"`
	LaunchAngleDeg *float64 `json:"launchAngleDeg"`
	DirectionDeg   *float64 `json:"directionDeg"` // positive = right of the target line
	BackSpinRpm    *float64 `json:"backSpinRpm"`
	SideSpinRpm    *float64 `json:"sideSpinRpm"`
	// PowerPct and SpinPct are the lie penalty applied, picked from the lie's range (API 1.1).
	PowerPct *float64 `json:"powerPct"`
	SpinPct  *float64 `json:"spinPct"`
	// API 1.1. Measured is the strike before the lie penalty; Club is usually nil here and arrives
	// on shot.completed instead; Projected is the flight on flat ground at sea level with no wind
	// (nil for a putt).
	Measured  *ShotMeasured  `json:"measured"`
	Club      *ShotClub      `json:"club"`
	Projected *ShotProjected `json:"projected"`
}

// ShotMeasured is the strike as the launch monitor read it, before the lie penalty and any power
// boost (API 1.1). Positive direction, spin axis and side spin are to the right for both hands.
type ShotMeasured struct {
	BallSpeedMs    *float64 `json:"ballSpeedMs"`
	LaunchAngleDeg *float64 `json:"launchAngleDeg"`
	DirectionDeg   *float64 `json:"directionDeg"`
	TotalSpinRpm   *float64 `json:"totalSpinRpm"`
	SpinAxisDeg    *float64 `json:"spinAxisDeg"`
	BackSpinRpm    *float64 `json:"backSpinRpm"`
	SideSpinRpm    *float64 `json:"sideSpinRpm"`
}

// ShotClub is the launch monitor's club data (API 1.1). Monitors that don't measure a value send 0,
// so use Measured and ImpactPoint rather than reading zeros as a perfect strike.
type ShotClub struct {
	HeadSpeedMs    *float64 `json:"headSpeedMs"`
	SmashFactor    *float64 `json:"smashFactor"`
	AttackAngleDeg *float64 `json:"attackAngleDeg"`
	PathDeg        *float64 `json:"pathDeg"`
	FaceAngleDeg   *float64 `json:"faceAngleDeg"`
	DynamicLoftDeg *float64 `json:"dynamicLoftDeg"`
	// ImpactPointXMm / YMm: where on the face the ball was struck, mm from the sweet spot;
	// +X toward the toe, +Y above centre.
	ImpactPointXMm *float64 `json:"impactPointXMm"`
	ImpactPointYMm *float64 `json:"impactPointYMm"`
}

func nonZero(vs ...*float64) bool {
	for _, v := range vs {
		if v != nil && *v != 0 {
			return true
		}
	}
	return false
}

// Measured reports that the monitor sent real club data: some value other than zero. All zeros
// means it measured nothing.
func (c *ShotClub) Measured() bool {
	return c != nil && nonZero(c.HeadSpeedMs, c.SmashFactor, c.AttackAngleDeg, c.PathDeg, c.FaceAngleDeg, c.DynamicLoftDeg)
}

// ImpactPoint is where on the face the ball was struck. ok is false when it wasn't measured: the
// spec sends 0, 0 then, so an exactly centred strike can't be told apart and also reads as unmeasured.
func (c *ShotClub) ImpactPoint() (xMm, yMm float64, ok bool) {
	if c == nil || !nonZero(c.ImpactPointXMm, c.ImpactPointYMm) {
		return 0, 0, false
	}
	return *c.ImpactPointXMm, *c.ImpactPointYMm, true
}

// ShotProjected is the flight the strike would have on flat ground at sea level with no wind: the
// game's "raw" numbers (API 1.1, on shot.launched).
type ShotProjected struct {
	CarryM          *float64 `json:"carryM"`
	ApexM           *float64 `json:"apexM"`
	OfflineM        *float64 `json:"offlineM"` // positive = right
	CurveM          *float64 `json:"curveM"`
	DescentAngleDeg *float64 `json:"descentAngleDeg"`
}

// ShotImpact is "shot.impact" (API 1.1): the ball in flight struck something. Kind is ground,
// trunk, leaves, water or cup. Surface is nil for leaves and cup. Bounced false on water means the
// ball sank; on ground it means the ball landed and stayed down.
type ShotImpact struct {
	ShotID   string  `json:"shotId"`
	PlayerID int     `json:"playerId"`
	Kind     string  `json:"kind"`
	Surface  *string `json:"surface"`
	Bounced  bool    `json:"bounced"`
}

// ShotCompleted is Pureplay's result for a shot.
type ShotCompleted struct {
	ShotID           string   `json:"shotId"`
	MatchID          string   `json:"matchId"`
	PlayerID         int      `json:"playerId"`
	HoleNumber       int      `json:"holeNumber"`
	StrokeNumber     int      `json:"strokeNumber"`
	Outcome          string   `json:"outcome"`
	PenaltyStrokes   int      `json:"penaltyStrokes"`
	IsPutt           bool     `json:"isPutt"`
	CarryM           *float64 `json:"carryM"`
	TotalM           *float64 `json:"totalM"`
	ApexM            *float64 `json:"apexM"`
	StartDistToHoleM *float64 `json:"startDistToHoleM"`
	EndDistToHoleM   *float64 `json:"endDistToHoleM"`
	Start            *Vec3    `json:"start"`
	End              *Vec3    `json:"end"`
	Lie              string   `json:"lie"`
	HoleStrokes      int      `json:"holeStrokes"`
	// API 1.1. OfflineM: where the ball finished off the aim line, positive = right (nil with no
	// aim). DescentAngleDeg: nil when the ball never landed.
	OfflineM        *float64 `json:"offlineM"`
	DescentAngleDeg *float64 `json:"descentAngleDeg"`
	// ConcededStrokes is the strokes this shot holed out without a swing: 1 for a gimme, 1 to 3 for
	// an auto-putt, else 0 (API 1.1).
	ConcededStrokes int           `json:"concededStrokes"`
	Measured        *ShotMeasured `json:"measured"`
	Club            *ShotClub     `json:"club"`
}

// ClubChanged is "player.club_changed".
type ClubChanged struct {
	PlayerID       int     `json:"playerId"`
	ShotID         *string `json:"shotId"`
	Previous       *string `json:"previous"`
	Current        *string `json:"current"`
	PreviousClubID *string `json:"previousClubId"`
	CurrentClubID  *string `json:"currentClubId"`
	Reason         string  `json:"reason"` // user_selected | api_command | auto
}

// AimChanged is "player.aim_changed". Current is nil when the aim marker is hidden.
type AimChanged struct {
	PlayerID int     `json:"playerId"`
	ShotID   *string `json:"shotId"`
	Previous *Vec3   `json:"previous"`
	Current  *Vec3   `json:"current"`
	Reason   string  `json:"reason"`
}

// BagChanged is "player.bag_changed".
type BagChanged struct {
	PlayerID int       `json:"playerId"`
	Bag      []BagClub `json:"bag"`
}

// LieChanged is "lie.changed".
// Reason is teed, ball_at_rest or aim_changed. On a machine that joined someone else's round
// ShotID is nil. See Lie for the slope conventions.
type LieChanged struct {
	ShotID            *string  `json:"shotId"`
	PlayerID          int      `json:"playerId"`
	Surface           *string  `json:"surface"`
	NormalWorld       *Vec3    `json:"normalWorld"`
	SlopeUpDownDeg    *float64 `json:"slopeUpDownDeg"`
	SlopeLeftRightDeg *float64 `json:"slopeLeftRightDeg"`
	SlopeFrame        string   `json:"slopeFrame"`
	Reason            string   `json:"reason"`
	LieEffect
}

// Event is one event as received. Data is the payload; decode it into the matching type above.
type Event struct {
	Name      string          // lower case, e.g. "shot.completed"
	Seq       int64           // per connection, +1 per event
	Time      string          // when Pureplay raised it (UTC, ISO-8601)
	RequestID string          // set on a snapshot answering state.get
	Data      json.RawMessage // payload
}

// envelope is any message from Pureplay.
type envelope struct {
	Type      string          `json:"type"`
	ID        *string         `json:"id"`
	OK        *bool           `json:"ok"`
	Event     string          `json:"event"`
	Seq       *int64          `json:"seq"`
	Time      string          `json:"time"`
	RequestID string          `json:"requestId"`
	Data      json.RawMessage `json:"data"`
	Error     *apiError       `json:"error"`
}

type apiError struct {
	Code         string   `json:"code"`
	Message      string   `json:"message"`
	Blockers     []string `json:"blockers"`
	RetryAfterMs float64  `json:"retryAfterMs"`
}
