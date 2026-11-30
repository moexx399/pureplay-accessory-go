// Package accessory is a Go client for the Pureplay Accessory API (Version 1), the WebSocket API
// Pureplay golf offers to apps that follow a round and, when the player allows it, change aim and
// club. Specification: https://github.com/PureplayGolf/Pureplay-Accessory (docs/protocol.md).
//
// It handles the connection end to end: the "binary" subprotocol, pairing with a saved token,
// subscribing with a snapshot, re-syncing on gaps, the 44xx close codes and reconnect backoff. It
// keeps a live State (players, bag, ball, aim, pin, readiness, last shot) with derived answers that
// are easy to get wrong from raw messages: Mode (menu / range / course), OnTee, OnGreen,
// DistanceToPinM and ElevationToPinM. It sends every command, plus safe helpers: AimRotate and
// AimMove (aim.set based), AimAt, ClubByType, ClubByName and PutterToggle.
//
// Quick start:
//
//	c := accessory.New(accessory.Config{
//		ClientName: "My Overlay",
//		Tokens:     accessory.FileTokenStore("pairing-token.json"),
//		Logf:       log.Printf,
//	})
//	c.OnEvent(func(e accessory.Event) {
//		if e.Name == "shot.completed" {
//			var s accessory.ShotCompleted
//			json.Unmarshal(e.Data, &s)
//			fmt.Printf("carry %.0f yd\n", *s.CarryM/accessory.MetresPerYard)
//		}
//	})
//	go c.Run(ctx)
//	...
//	c.ClubNext(ctx)               // needs the "control" scope
//	c.AimRotate(ctx, 2)           // 2° right
//
// Things learned against real Pureplay builds (November 2026) that this package handles:
//
//   - Apps must send text frames. Pureplay sends binary frames but silently ignores a binary "pair".
//   - aim.nudge rotates the world origin about the ball when the aim marker is hidden, so the aim
//     jumps far away. AimRotate and AimMove compute the target and use aim.set instead.
//   - After a new hole starts, a player's lie, club and distanceToHoleM can still be the previous
//     hole's. OnGreen and OnTee use the per-hole flag and stroke count; DistanceToPinM uses the ball
//     and pin positions.
//   - Entering the driving range from the menu sends no match or hole events, so the client also
//     re-reads the state on phase and shot-setup events and every RefreshInterval.
//   - Practice areas report an active match with zero holes (Mode returns ModeRange).
package accessory
