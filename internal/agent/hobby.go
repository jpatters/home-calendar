package agent

import (
	"fmt"
	"hash/fnv"
	"time"
)

// The hobby schedule mirrors the display's (web/src/display/agent/scene.ts) so
// Ziggy knows what he was drawn doing; web/src/display/agent/hobbies.fixture.json
// is checked against both.

var hobbies = []string{"read", "game", "paint", "music"}

// wanderSlots of every 16 quarter hours are spent pottering about.
const wanderSlots = 4

// biscuitRunMinutes is how long Biscuit runs on her wheel at the start of each
// quarter hour by day.
const biscuitRunMinutes = 2

var activityDescriptions = map[string]string{
	"read":   "reading a book on your rug",
	"game":   "playing a game on your handheld console",
	"paint":  "painting a picture at your easel",
	"music":  "strumming your little guitar",
	"wander": "pottering about your room",
	"cheer":  "cheering Biscuit on while she ran on her wheel",
}

// DescribeActivity says what Ziggy was doing, for him to talk about.
func DescribeActivity(id string) string {
	return activityDescriptions[id]
}

// ActivityAt is what Ziggy is up to at t's wall-clock time when nobody needs
// him: one activity per quarter hour, picked by a hash of the date and quarter
// so the display and server agree, with a hobby that would repeat the previous
// quarter's moving on to the next. Pottering about while Biscuit runs, he
// cheers her on. It is "" in quiet hours, when he is asleep.
func ActivityAt(t time.Time, quietStart, quietEnd string) string {
	if inQuietHours(t, quietStart, quietEnd) {
		return ""
	}
	minute := t.Hour()*60 + t.Minute()
	planned := dayPlan(t.Format("2006-01-02"))[minute/15]
	if planned == "wander" && minute%15 < biscuitRunMinutes {
		return "cheer"
	}
	return planned
}

func dayPlan(date string) [96]string {
	var plan [96]string
	prev := ""
	for quarter := range plan {
		h := fnv.New32a()
		fmt.Fprintf(h, "%s#%d", date, quarter)
		slot := int(h.Sum32() % 16)
		a := "wander"
		if slot >= wanderSlots {
			a = hobbies[(slot-wanderSlots)%len(hobbies)]
		}
		if a != "wander" && a == prev {
			a = hobbies[(indexOf(hobbies, a)+1)%len(hobbies)]
		}
		plan[quarter] = a
		prev = a
	}
	return plan
}

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}
