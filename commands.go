package accessory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// CommandResult is the state Pureplay reports after a command (it may clamp or snap what you asked).
type CommandResult struct {
	PlayerID int             `json:"playerId"`
	Club     string          `json:"club"`
	ClubID   *string         `json:"clubId"`
	Aim      *Vec3           `json:"aim"`      // aim commands: nil when the marker is hidden
	DeltaDeg *float64        `json:"deltaDeg"` // aim.nudge: what was applied after clamping
	Raw      json.RawMessage `json:"-"`
}

// CommandError is Pureplay refusing a command (or the client not being able to send it).
type CommandError struct {
	Code     string // not_ready, not_allowed, forbidden_scope, bad_request, unknown_command, rate_limited, offline, timeout...
	Message  string
	Blockers []string // for not_ready
	// RetryAfter is how long Pureplay asks you to wait before sending again (rate_limited), else 0.
	RetryAfter time.Duration
}

func (e *CommandError) Error() string {
	if len(e.Blockers) > 0 {
		return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, strings.Join(e.Blockers, ", "))
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// ErrNoActivePlayer: nobody local is up (menu, loading, or another machine's turn).
var ErrNoActivePlayer = &CommandError{Code: "not_ready", Message: "No active local player."}

// Command sends any command and waits for Pureplay's answer. data may be nil; playerId defaults to
// the active player. Needs the "control" scope and readiness.controllable.
func (c *Client) Command(ctx context.Context, name string, data map[string]any) (CommandResult, error) {
	c.mu.Lock()
	if c.status.State != StateConnected {
		msg := c.status.Message
		c.mu.Unlock()
		return CommandResult{}, &CommandError{Code: "offline", Message: msg}
	}
	if !contains(c.status.Scopes, "control") {
		c.mu.Unlock()
		return CommandResult{}, &CommandError{Code: "forbidden_scope", Message: fmt.Sprintf("Paired read-only: re-approve %q in Pureplay with control.", c.cfg.ClientName)}
	}
	c.reqN++
	id := fmt.Sprintf("c-%d", c.reqN)
	ch := make(chan envelope, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	drop := func() { c.mu.Lock(); delete(c.pending, id); c.mu.Unlock() }
	if data == nil {
		data = map[string]any{}
	}
	if err := c.send(map[string]any{"type": "command", "id": id, "command": name, "data": data}); err != nil {
		drop()
		return CommandResult{}, &CommandError{Code: "offline", Message: err.Error()}
	}
	timer := time.NewTimer(c.cfg.CommandTimeout)
	defer timer.Stop()
	select {
	case m, ok := <-ch:
		if !ok {
			return CommandResult{}, &CommandError{Code: "offline", Message: "Connection to Pureplay closed."}
		}
		if m.OK == nil || !*m.OK {
			e := &CommandError{Code: "error", Message: "refused"}
			if m.Error != nil {
				e.Code, e.Message, e.Blockers = m.Error.Code, m.Error.Message, m.Error.Blockers
				e.RetryAfter = time.Duration(m.Error.RetryAfterMs * float64(time.Millisecond))
			}
			return CommandResult{}, e
		}
		var r CommandResult
		json.Unmarshal(m.Data, &r)
		r.Raw = m.Data
		if strings.HasPrefix(name, "aim.") { // keep our copy of the aim in step with the game
			c.mu.Lock()
			c.st.player(r.PlayerID).Aim = r.Aim
			c.mu.Unlock()
			c.changed()
		}
		return r, nil
	case <-timer.C:
		drop()
		return CommandResult{}, &CommandError{Code: "timeout", Message: "No reply from Pureplay."}
	case <-ctx.Done():
		drop()
		return CommandResult{}, ctx.Err()
	}
}

// ---------------------------------------------------------------- plain commands (active player)

func (c *Client) ClubNext(ctx context.Context) (CommandResult, error) {
	return c.Command(ctx, CmdClubNext, nil)
}
func (c *Client) ClubPrev(ctx context.Context) (CommandResult, error) {
	return c.Command(ctx, CmdClubPrev, nil)
}

// ClubReset selects Pureplay's suggested club (only when club suggestion is on for the round).
func (c *Client) ClubReset(ctx context.Context) (CommandResult, error) {
	return c.Command(ctx, CmdClubReset, nil)
}

// ClubSet selects a bag club by its clubId.
func (c *Client) ClubSet(ctx context.Context, clubID string) (CommandResult, error) {
	return c.Command(ctx, CmdClubSet, map[string]any{"clubId": clubID})
}

// AimReset applies Pureplay's default aim for where the ball lies.
func (c *Client) AimReset(ctx context.Context) (CommandResult, error) {
	return c.Command(ctx, CmdAimReset, nil)
}

// AimSet aims at a world position.
func (c *Client) AimSet(ctx context.Context, target Vec3) (CommandResult, error) {
	return c.Command(ctx, CmdAimSet, map[string]any{"target": target})
}

// AimNudge sends Pureplay's own aim.nudge. Since protocol 1.1 it turns the line to the pin when no
// aim marker is placed (2026-11 builds rotated the world origin instead).
func (c *Client) AimNudge(ctx context.Context, deltaDeg float64) (CommandResult, error) {
	return c.Command(ctx, CmdAimNudge, map[string]any{"deltaDeg": deltaDeg})
}

// ---------------------------------------------------------------- helpers

// active returns the active player's id and a copy of them.
func (c *Client) active() (int, *Player, State) {
	s := c.State()
	id, ok := s.ActivePlayerID()
	if !ok {
		return 0, nil, s
	}
	return id, s.Active(), s
}

// AimRotate turns the aim about the ball by deltaDeg (positive = right), using aim.set. It starts
// from the current aim, or the pin when Pureplay hides the marker, so it never jumps (see AimNudge).
func (c *Client) AimRotate(ctx context.Context, deltaDeg float64) (CommandResult, error) {
	id, p, s := c.active()
	base := aimBase(p, s)
	if p == nil || p.Ball == nil || base == nil {
		// Since 2026-12-04 Pureplay sends positions (and allows aim.set) only to approved apps:
		// fall back to its own aim.nudge, which turns the line to the pin when no marker is placed.
		return c.AimNudge(ctx, deltaDeg)
	}
	r, err := c.Command(ctx, CmdAimSet, map[string]any{"playerId": id, "target": RotateAim(*p.Ball, *base, deltaDeg)})
	var ce *CommandError
	if errors.As(err, &ce) && ce.Code == "forbidden_scope" {
		return c.AimNudge(ctx, deltaDeg)
	}
	return r, err
}

// AimMove moves the aim point along the line from the ball to the aim (forward, metres; negative =
// shorter) and across it (right, metres; negative = left), using aim.set.
func (c *Client) AimMove(ctx context.Context, forwardM, rightM float64) (CommandResult, error) {
	id, p, s := c.active()
	base := aimBase(p, s)
	if p == nil || p.Ball == nil || base == nil {
		return CommandResult{}, &CommandError{Code: "not_ready", Message: "Pureplay doesn't share ball and aim positions with this app (approved apps only), so the aim can't be moved."}
	}
	target, ok := MoveAim(*p.Ball, *base, forwardM, rightM)
	if !ok {
		return CommandResult{}, &CommandError{Code: "bad_request", Message: "That would put the aim behind the ball."}
	}
	return c.Command(ctx, CmdAimSet, map[string]any{"playerId": id, "target": target})
}

// AimAt aims at a ground position (x, y); the height is taken from the pin (or the ball).
func (c *Client) AimAt(ctx context.Context, x, y float64) (CommandResult, error) {
	id, p, s := c.active()
	if p == nil {
		return CommandResult{}, ErrNoActivePlayer
	}
	z := 0.0
	if pin := s.Pin(); pin != nil {
		z = pin[2]
	} else if p.Ball != nil {
		z = p.Ball[2]
	}
	return c.Command(ctx, CmdAimSet, map[string]any{"playerId": id, "target": Vec3{x, y, z}})
}

func aimBase(p *Player, s State) *Vec3 {
	if p == nil {
		return nil
	}
	if p.Aim != nil {
		return p.Aim
	}
	return s.Pin()
}

// ClubByType selects the first bag club of a type ("Driver", "Iron7", "PitchingWedge"...).
func (c *Client) ClubByType(ctx context.Context, clubType string) (CommandResult, error) {
	return c.pick(ctx, func(b BagClub) bool { return strings.EqualFold(b.Type, clubType) }, clubType)
}

// ClubByName selects the first bag club whose name contains the text, ignoring case ("52°" finds
// "Modern 52° Wedge"). Use it when clubs share a type: Pureplay files a 52° wedge as a GapWedge.
func (c *Client) ClubByName(ctx context.Context, name string) (CommandResult, error) {
	want := strings.ToLower(strings.TrimSpace(name))
	return c.pick(ctx, func(b BagClub) bool { return want != "" && strings.Contains(strings.ToLower(b.Name), want) }, fmt.Sprintf("club named %q", name))
}

func (c *Client) pick(ctx context.Context, match func(BagClub) bool, what string) (CommandResult, error) {
	id, p, _ := c.active()
	if p == nil || p.Bag == nil {
		return CommandResult{}, &CommandError{Code: "not_ready", Message: "No active local player with a bag."}
	}
	for _, b := range p.Bag {
		if match(b) {
			return c.Command(ctx, CmdClubSet, map[string]any{"playerId": id, "clubId": b.ClubID})
		}
	}
	return CommandResult{}, &CommandError{Code: "bad_request", Message: fmt.Sprintf("No %s in the active bag.", what)}
}

// PutterToggle selects the putter, or, holding the putter, goes back to the club held before it
// (else Pureplay's suggested club, else the previous club in the bag).
func (c *Client) PutterToggle(ctx context.Context) (CommandResult, error) {
	id, p, s := c.active()
	if p == nil || p.Bag == nil {
		return CommandResult{}, &CommandError{Code: "not_ready", Message: "No active local player with a bag."}
	}
	if p.Club != "Putter" {
		return c.ClubByType(ctx, "Putter")
	}
	for _, b := range p.Bag {
		if b.ClubID == p.PreviousClubID && p.PreviousClubID != "" {
			return c.Command(ctx, CmdClubSet, map[string]any{"playerId": id, "clubId": b.ClubID})
		}
	}
	if s.Readiness.Allows(CmdClubReset) {
		return c.Command(ctx, CmdClubReset, map[string]any{"playerId": id})
	}
	return c.Command(ctx, CmdClubPrev, map[string]any{"playerId": id})
}

// ---------------------------------------------------------------- aim geometry

// RotateAim turns aim about ball by deg on the ground plane. Positive = right, the same way as
// Pureplay's aim.nudge (Unreal axes: rotating x toward +y). Height is kept.
func RotateAim(ball, aim Vec3, deg float64) Vec3 {
	th := deg * math.Pi / 180
	dx, dy := aim[0]-ball[0], aim[1]-ball[1]
	return Vec3{ball[0] + dx*math.Cos(th) - dy*math.Sin(th), ball[1] + dx*math.Sin(th) + dy*math.Cos(th), aim[2]}
}

// MoveAim moves aim by forward/right metres relative to the ball-to-aim line. It refuses (ok=false)
// to bring the aim closer than 3 m in front of the ball, where its direction would flip.
func MoveAim(ball, aim Vec3, forward, right float64) (Vec3, bool) {
	dx, dy := aim[0]-ball[0], aim[1]-ball[1]
	l := math.Hypot(dx, dy)
	if l < 0.01 {
		return aim, false
	}
	ux, uy := dx/l, dy/l
	rx, ry := -uy, ux // 90° to the right
	nx, ny := aim[0]+ux*forward+rx*right, aim[1]+uy*forward+ry*right
	if (nx-ball[0])*ux+(ny-ball[1])*uy < 3 {
		return aim, false
	}
	return Vec3{nx, ny, aim[2]}, true
}

// IsCommandError reports whether err is Pureplay refusing with this code.
func IsCommandError(err error, code string) bool {
	var ce *CommandError
	return errors.As(err, &ce) && ce.Code == code
}
