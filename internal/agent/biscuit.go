package agent

import (
	"fmt"
	"hash/fnv"
	"time"
)

// Biscuit's schedule mirrors the display's (web/src/display/agent/scene.ts) so
// Ziggy knows what she is drawn doing;
// web/src/display/agent/biscuit.fixture.json is checked against both.

// biscuitSlotMinutes is how long each state of Biscuit's schedule lasts.
const biscuitSlotMinutes = 5

// The hash of a date and slot picks one entry of the table for the slot, so
// each state's share is its count out of 20.
var (
	biscuitByNight = []string{
		"wheel", "wheel", "wheel", "wheel", "wheel", "wheel", "wheel", "wheel", "wheel", "wheel", "wheel", "wheel",
		"eat", "eat", "drink", "drink", "groom", "groom", "dig", "dig",
	}
	biscuitByDay = []string{
		"nap", "nap", "nap", "nap", "nap", "nap", "nap", "nap", "nap", "nap", "nap", "nap", "nap",
		"wheel", "eat", "drink", "groom", "peek", "dig", "dig",
	}
)

var biscuitDescriptions = map[string]string{
	"nap":   "Biscuit is curled up asleep in her nest.",
	"wheel": "Biscuit is running on her wheel.",
	"eat":   "Biscuit is eating at her food bowl.",
	"drink": "Biscuit is drinking from her water bottle.",
	"groom": "Biscuit is washing her face.",
	"peek":  "Biscuit is standing at the bars of her cage, looking out at the room.",
	"dig":   "Biscuit is burrowing in her bedding.",
}

// DescribeBiscuit says in one sentence what Biscuit is doing in the given
// state: "nap", "wheel", "eat", "drink", "groom", "peek" or "dig".
func DescribeBiscuit(state string) string {
	return biscuitDescriptions[state]
}

// BiscuitAt is what Biscuit is doing at t's wall-clock time: one state per
// five-minute slot, picked by a hash of the date and slot so the display and
// server agree. In quiet hours she is mostly on her wheel with short breaks to
// eat, drink, groom and dig; by day she mostly naps with short spells of the
// other states, and she always runs on her wheel in the first two minutes of
// each quarter hour (when Ziggy cheers her on).
func BiscuitAt(t time.Time, quietStart, quietEnd string) string {
	quiet := InQuietHours(t, quietStart, quietEnd)
	minute := t.Hour()*60 + t.Minute()
	if !quiet && minute%15 < biscuitRunMinutes {
		return "wheel"
	}
	table := biscuitByDay
	if quiet {
		table = biscuitByNight
	}
	h := fnv.New32a()
	fmt.Fprintf(h, "%s~%d", t.Format("2006-01-02"), minute/biscuitSlotMinutes)
	return table[int(h.Sum32()%uint32(len(table)))]
}
