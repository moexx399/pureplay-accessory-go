package accessory

import "math"

// Unit conversions (exact).
const (
	MetresPerYard = 0.9144
	MetresPerFoot = 0.3048
	MetresPerInch = 0.0254
	MSPerMph      = 0.44704
)

// Putt is distance, rise or fall, and the flat distance a shot plays like.
type Putt struct {
	Green     bool    `json:"green"`     // true: feet and inches; false: yards and feet
	Dist      float64 `json:"dist"`      // ft (green) or yd
	Elev      float64 `json:"elev"`      // in (green) or ft; positive = uphill
	PlaysLike float64 `json:"playsLike"` // ft (green) or yd
	Stimp     float64 `json:"stimp"`     // green speed used
}

// Stimpmeter: the ball leaves the ramp at about 1.83 m/s and rolls <stimp> feet on a flat green.
const stimpReleaseSpeed = 1.83 // m/s
const gravity = 9.81

// ReadPutt works out distance, elevation and plays-like from ball to pin.
//
// On the green: rolling to a stop, the ball's energy goes into rolling resistance (mu*g per metre)
// and climbing (g per metre of height), so a putt of length L rising h plays like L + h/mu on the
// flat, with mu = v^2 / (2 g d) from the Stimpmeter: about 1.5 ft per inch of rise at Stimp 10.
// Off the green it uses the usual 1 yard per yard of elevation. Returns nil when ball and pin coincide.
func ReadPutt(ball, pin Vec3, stimp float64, onGreen bool) *Putt {
	if stimp <= 0 {
		stimp = 10
	}
	d := math.Hypot(pin[0]-ball[0], pin[1]-ball[1])
	h := pin[2] - ball[2]
	if d <= 0 {
		return nil
	}
	if onGreen {
		mu := stimpReleaseSpeed * stimpReleaseSpeed / (2 * gravity * stimp * MetresPerFoot)
		return &Putt{Green: true, Dist: d / MetresPerFoot, Elev: h / MetresPerInch, PlaysLike: math.Max(d+h/mu, 0) / MetresPerFoot, Stimp: stimp}
	}
	return &Putt{Dist: d / MetresPerYard, Elev: h / MetresPerFoot, PlaysLike: math.Max(d+h, 0) / MetresPerYard, Stimp: stimp}
}

// Wind relative to the target line. DirDeg is where the wind blows to, clockwise from straight down
// the target line: 0 = helping (behind you), 180 = into you, 90 = blowing left to right.
type Wind struct {
	Mph    float64 `json:"mph"`
	DirDeg float64 `json:"dirDeg"`
}

// MetresPerSecondToMph converts a wind speed.
const MetresPerSecondToMph = 2.2369362920544

// WorldBearing is the compass bearing (0 = north, 90 = east) of the line from one world position to
// another. Pureplay's world has +X east and +Y south (checked against the game's wind arrow).
// northOffsetDeg is added to the result, should a course turn out to differ.
func WorldBearing(from, to Vec3, northOffsetDeg float64) float64 {
	b := math.Atan2(to[0]-from[0], from[1]-to[1])*180/math.Pi + northOffsetDeg
	return math.Mod(math.Mod(b, 360)+360, 360)
}

// WindAlong turns the round's wind (a compass bearing, API 1.1 settings.conditions) into wind
// relative to the line from one position to another. nil when the conditions carry no wind.
func WindAlong(c *Conditions, from, to Vec3, northOffsetDeg float64) *Wind {
	if c == nil || c.WindSpeedMs == nil {
		return nil
	}
	w := &Wind{Mph: *c.WindSpeedMs * MetresPerSecondToMph}
	if c.WindTowardDeg != nil {
		d := *c.WindTowardDeg - WorldBearing(from, to, northOffsetDeg)
		w.DirDeg = math.Mod(math.Mod(d, 360)+360, 360)
	}
	return w
}

// Components splits the wind into head (positive = into you, negative = helping) and cross
// (positive = blowing to the right) parts, in mph.
func (w Wind) Components() (head, cross float64) {
	th := w.DirDeg * math.Pi / 180
	return -w.Mph * math.Cos(th), w.Mph * math.Sin(th)
}

// PlaysLikeRules are the rules of thumb for approach shots.
type PlaysLikeRules struct {
	ElevYdPerYd         float64 // yards added per yard of rise (1 = the usual 1:1 rule)
	HeadPctPerMph       float64 // headwind: % of the distance added per mph
	TailPctPerMph       float64 // tailwind: % taken off per mph
	CrossYdPerMphPer100 float64 // crosswind drift: yards per mph per 100 yards
}

// DefaultPlaysLikeRules: 1 yd per yd of elevation, +1 %/mph into the wind, -0.5 %/mph downwind,
// 0.5 yd of drift per mph per 100 yd.
var DefaultPlaysLikeRules = PlaysLikeRules{ElevYdPerYd: 1, HeadPctPerMph: 1, TailPctPerMph: 0.5, CrossYdPerMphPer100: 0.5}

// Approach is a plays-like reading for a full or part shot.
type Approach struct {
	DistYd       float64 `json:"distYd"`
	ElevFt       float64 `json:"elevFt"`       // positive = uphill
	HeadMph      float64 `json:"headMph"`      // positive = into you
	CrossMph     float64 `json:"crossMph"`     // positive = to the right
	PowerPct     float64 `json:"powerPct"`     // the lie's power (100 = no penalty)
	ElevEffectYd float64 `json:"elevEffectYd"` // what each part adds (negative = plays shorter)
	WindEffectYd float64 `json:"windEffectYd"`
	LieEffectYd  float64 `json:"lieEffectYd"`
	PlaysLikeYd  float64 `json:"playsLikeYd"`
	AimYd        float64 `json:"aimYd"` // aim this far right (negative = left) to allow for the crosswind
}

// ApproachPlaysLike combines elevation, wind and the lie's power into the distance a shot plays like.
// wind and powerPct may be nil when unknown (no effect).
func ApproachPlaysLike(distYd, elevFt float64, wind *Wind, powerPct *float64, r PlaysLikeRules) Approach {
	a := Approach{DistYd: distYd, ElevFt: elevFt, PowerPct: 100}
	a.ElevEffectYd = elevFt / 3 * r.ElevYdPerYd
	base := distYd + a.ElevEffectYd
	if wind != nil {
		a.HeadMph, a.CrossMph = wind.Components()
		if a.HeadMph >= 0 {
			a.WindEffectYd = base * r.HeadPctPerMph / 100 * a.HeadMph
		} else {
			a.WindEffectYd = base * r.TailPctPerMph / 100 * a.HeadMph
		}
		a.AimYd = -a.CrossMph * distYd / 100 * r.CrossYdPerMphPer100
	}
	plays := base + a.WindEffectYd
	if powerPct != nil && *powerPct > 0 {
		a.PowerPct = *powerPct
		a.LieEffectYd = plays/(*powerPct/100) - plays
		plays += a.LieEffectYd
	}
	a.PlaysLikeYd = math.Max(plays, 0)
	return a
}
