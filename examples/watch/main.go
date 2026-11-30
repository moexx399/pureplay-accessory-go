// watch pairs with Pureplay and prints what happens: connection status, club changes and each shot.
//
//	go run ./examples/watch -name "My Watcher"
//
// Approve the app in Pureplay the first time; the token is saved next to the program after that.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"

	accessory "github.com/moexx399/pureplay-accessory-go"
)

func main() {
	name := flag.String("name", "Accessory Watcher", "name shown in Pureplay's approval prompt")
	url := flag.String("url", accessory.DefaultURL, "Pureplay accessory address")
	tokenFile := flag.String("token", "watch-token.json", "where to keep the pairing token")
	flag.Parse()

	c := accessory.New(accessory.Config{
		URL:        *url,
		ClientName: *name,
		Tokens:     accessory.FileTokenStore(*tokenFile),
		Logf:       log.Printf,
	})

	c.OnEvent(func(e accessory.Event) {
		switch e.Name {
		case "player.club_changed":
			s := c.State()
			if p := s.Active(); p != nil {
				fmt.Printf("club: %s\n", p.ClubName())
			}
		case "shot.completed":
			var shot accessory.ShotCompleted
			if json.Unmarshal(e.Data, &shot) == nil && shot.CarryM != nil && shot.TotalM != nil {
				fmt.Printf("shot %d: carry %.0f yd, total %.0f yd, %s\n", shot.StrokeNumber,
					*shot.CarryM/accessory.MetresPerYard, *shot.TotalM/accessory.MetresPerYard, shot.Outcome)
			}
		case "state.snapshot":
			s := c.State()
			if d, ok := s.DistanceToPinM(); ok && s.Mode() == accessory.ModeCourse {
				h, _ := s.ElevationToPinM()
				fmt.Printf("%s hole %d: %.0f yd to the pin, %+.1f ft\n", s.Mode(), s.Hole.Number, d/accessory.MetresPerYard, h/accessory.MetresPerFoot)
			}
		}
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	c.Run(ctx)
}
