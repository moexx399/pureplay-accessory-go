# pureplay-accessory-go

A Go client for the **[Pureplay Accessory API](https://github.com/PureplayGolf/Pureplay-Accessory)** (Version 1): the WebSocket API that Pureplay golf offers to apps that follow a round and, when the player allows it, change aim and club.

```
go get github.com/moexx399/pureplay-accessory-go
```

```go
import accessory "github.com/moexx399/pureplay-accessory-go"

c := accessory.New(accessory.Config{
    ClientName: "My Overlay",                                  // shown in Pureplay's approval prompt
    Tokens:     accessory.FileTokenStore("pairing-token.json"), // approve once, remembered after that
    Logf:       log.Printf,
})
c.OnEvent(func(e accessory.Event) {
    if e.Name == "shot.completed" {
        var shot accessory.ShotCompleted
        json.Unmarshal(e.Data, &shot)
        fmt.Printf("carry %.0f yd\n", *shot.CarryM/accessory.MetresPerYard)
    }
})
go c.Run(ctx)

s := c.State()                 // a copy: safe to keep and read (don't write through its pointers)
d, _ := s.DistanceToPinM()     // straight line, matches the game's HUD
c.ClubByName(ctx, "52°")       // commands need the player to allow control
c.AimRotate(ctx, 2)            // 2° right
```

A complete program is in [`examples/watch`](examples/watch): `go run ./examples/watch`.

## What it does

**Connection.** It uses the `binary` subprotocol and pairs with a saved token. While the approval prompt is pending it reports `StatePairingPending`. It subscribes with a snapshot and re-syncs with `state.get` when an event is missed. It follows the 44xx close codes:
- 4401: the token is cleared and the client pairs again.
- 4403 / 4408: it stops until you call `Retry`.
- 4429: it waits as long as Pureplay asks.

Otherwise it reconnects with a 1 s → 30 s backoff, and drops cached state when Pureplay restarts. `Status()` reports where it stands; `CanControl()` says whether commands are allowed.

**State.** `State()` returns the session, course, hole and pin, turn, readiness, players with their bags, ball and aim, the current lie, and the last shot. `LastShot` carries the launch (`Launched`, including API 1.1 `Projected`), and the 1.1 `Measured` strike and `Club` data. `ShotClub.Measured()` / `ImpactPoint()` treat the zeros Pureplay sends for unmeasured values as missing. `ShotImpact` decodes `shot.impact`. Derived answers:

| Method | Answer |
|---|---|
| `Mode()` | `menu`, `range` (driving range and practice areas) or `course` |
| `Active()` | the player who is up |
| `OnTee()` / `OnGreen()` | no stroke yet on this hole / ball on the green |
| `DistanceToPinM()` / `ElevationToPinM()` | ball to pin, straight line / pin height minus ball height |
| `Player.ClubName()` | the held club's name from the bag ("Modern 7-Iron") |

**Commands.** `Command` sends any command and returns Pureplay's reply. There are typed wrappers (`ClubNext`, `ClubPrev`, `ClubSet`, `ClubReset`, `AimSet`, `AimReset`, `AimNudge`) and helpers:

| Helper | Does |
|---|---|
| `AimRotate(deg)` | turns the aim about the ball (positive = right), from the aim or the pin |
| `AimMove(forward, right)` | moves the aim along / across the ball-to-aim line, in metres |
| `AimAt(x, y)` | aims at a ground position |
| `ClubByType("Iron7")` / `ClubByName("52°")` | picks a bag club |
| `PutterToggle()` | putter, and back to the club held before it |

Refusals come back as `*CommandError` (`IsCommandError(err, "not_ready")`). There are also pure helpers: `RotateAim`, `MoveAim`, and `ReadPutt` (distance, elevation and plays-like at a Stimpmeter green speed).

## Things it handles that the spec doesn't tell you

These were found against real Pureplay builds (November 2026):

- **Apps must send text frames.** Pureplay sends binary frames, but a `pair` sent as a binary frame is silently ignored: no prompt, no error.
- **`aim.nudge` with a hidden aim marker** rotated the world origin about the ball on 2026-11 builds, so the aim jumped far off to one side; API 1.1 turns the line to the pin instead. `AimRotate` works out the target and uses `aim.set` when it can. Since 2026-12-04, `aim.set` and world positions are for [approved apps](https://github.com/PureplayGolf/Pureplay-Accessory/blob/main/docs/protocol.md#restricted-to-approved-apps) only, so for other apps `AimRotate` falls back to `aim.nudge`, and `AimMove` / `AimAt` can't work.
- **Stale data after a new hole.** A player's `lie`, `club` and `distanceToHoleM` can still be the previous hole's on the next tee. `OnGreen` / `OnTee` use the per-hole flag and stroke count, and `DistanceToPinM` uses the ball and pin positions.
- **Entering the driving range from the menu sends no match or hole events.** The client also re-reads the state on phase and shot-setup events, and every `RefreshInterval` (10 s; set it negative to turn it off).
- **Practice areas** report an active match with zero holes. A snapshot taken in the menu can say "no match" while the range waits for a shot. `Mode()` covers both.
- A Pureplay **52° wedge is a `GapWedge`**, like the gap wedge, so pick wedges by name.

## Before you ship

- In Pureplay, **Settings → Accessories**: *Allow apps from* = **This PC** (or *Your network* for a phone or tablet), *Ask about new apps* on, and **Let Apps Change Aim and Club** on if you send commands.
- Using the API means agreeing to Pureplay's [Accessory API Terms](https://github.com/PureplayGolf/Pureplay-Accessory/blob/main/TERMS.md). Pureplay asks app developers to [register their app](https://github.com/PureplayGolf/Pureplay-Accessory#readme).
- There is no command to play a shot, by design.

## Tests

`go test ./...` runs against a mock Pureplay server (in `mock_test.go`) that speaks the protocol and, like the game, ignores binary frames from apps. It covers:
- pairing and token reuse;
- the close codes and `Retry`;
- resync on a missed event;
- every command helper;
- the derived state, including the stale-data cases above.

## Changes and releases

The changelog is managed by [changie](https://changie.dev). Every PR adds an entry (CI checks for one unless the PR has the `skip-changelog` label):

```
changie new
```

To cut a release, run the **Prepare release** workflow from the Actions tab. It batches the entries in `.changes/unreleased` into a new version (worked out from the change kinds, or the bump you pick), updates `CHANGELOG.md` and opens a `release/vX.Y.Z` PR. Merging that PR runs **Release**. After the tests pass, it waits for approval (**Review deployments** on the run), then tags the version and publishes a GitHub release with the notes. While the module is below v1, breaking changes bump the minor version.

## License

MIT. See [LICENSE](LICENSE).
