// Package state defines the account state machine. Accounts change state only
// through transitions listed here; anything else is rejected.
package state

import "fmt"

// State is an account's position in the pipeline.
type State string

// Account states. See docs/ARCHITECTURE.md section 3.
const (
	Discovered       State = "discovered"
	Enriched         State = "enriched"
	Disqualified     State = "disqualified"
	Qualified        State = "qualified"
	ContactFound     State = "contact_found"
	ChampionPath     State = "champion_path"
	BriefReady       State = "brief_ready"
	AwaitingApproval State = "awaiting_approval"
	Contacted        State = "contacted"
	Replied          State = "replied"
	Dormant          State = "dormant"
	Nurture          State = "nurture"
	MeetingBooked    State = "meeting_booked"
	Won              State = "won"
	Lost             State = "lost"
	Suppressed       State = "suppressed"
)

var allowed = map[State][]State{
	Discovered:       {Enriched},
	Enriched:         {Qualified, Disqualified, Enriched},
	Qualified:        {ContactFound, ChampionPath},
	ContactFound:     {BriefReady},
	ChampionPath:     {BriefReady},
	BriefReady:       {AwaitingApproval},
	AwaitingApproval: {Contacted, BriefReady},
	Contacted:        {AwaitingApproval, Replied, Dormant},
	Replied:          {MeetingBooked, Nurture},
	MeetingBooked:    {Won, Lost},
}

// terminal states never leave.
var terminal = map[State]bool{Suppressed: true, Won: true, Lost: true}

// Check reports whether moving from one state to another is permitted.
// Any non-terminal state may move to Suppressed.
func Check(from, to State) error {
	if terminal[from] {
		return fmt.Errorf("state: %s is terminal", from)
	}
	if to == Suppressed {
		return nil
	}
	for _, s := range allowed[from] {
		if s == to {
			return nil
		}
	}
	return fmt.Errorf("state: transition %s -> %s not allowed", from, to)
}
