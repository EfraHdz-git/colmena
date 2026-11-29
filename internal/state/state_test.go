package state

import "testing"

func TestCheck(t *testing.T) {
	cases := []struct {
		from, to State
		ok       bool
	}{
		{Discovered, Enriched, true},
		{Discovered, Contacted, false}, // no skipping steps
		{Enriched, Qualified, true},
		{BriefReady, Contacted, false}, // nothing is sent without approval
		{AwaitingApproval, Contacted, true},
		{Contacted, Suppressed, true},
		{Suppressed, Discovered, false}, // terminal
		{Won, Suppressed, false},
	}
	for _, c := range cases {
		err := Check(c.from, c.to)
		if (err == nil) != c.ok {
			t.Errorf("Check(%s, %s) = %v, want ok=%v", c.from, c.to, err, c.ok)
		}
	}
}
