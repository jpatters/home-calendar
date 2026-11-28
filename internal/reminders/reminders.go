// Package reminders reaches Apple Reminders lists through the small
// Reminders service (cmd/reminders-bridge) that runs on a Mac signed into
// the household's iCloud account. Apple has no server API for Reminders, so
// the Mac's EventKit is the only reliable way in, shared lists included.
package reminders

// List is a Reminders list.
type List struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Item is an open (not completed) reminder.
type Item struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}
