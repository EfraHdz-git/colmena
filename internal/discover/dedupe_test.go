package discover

import "testing"

// Real pairs observed in the Guadalajara data (coordinates offset to ~8-15 m).
func TestSameCampus(t *testing.T) {
	const lat, lng = 20.6700, -103.3900
	near := lat + 0.00008 // about 9 m north
	cases := []struct {
		a, b string
		lat2 float64
		want bool
	}{
		{"COLEGIO COZUMEL", "PRIMARIA COZUMEL", near, true},
		{"COLEGIO JEAN PIAGET PREESCOLAR", "JEAN PEAGET - PRIMARIA", near, true},               // typo
		{"PREESCOLAR FRANCISCO LARROYO", "ESCUELA PRIMARIA FRANCISCO LAROYO EMPA", near, true}, // typo
		{"KINDER WALTER ELIAS DISNEY", "COLEGIO KIPLING COUNTRY SCHOOL", near, false},          // neighbors
		{"JARDIN DE NIÑOS", "COLEGIO FRANCISCANO SANTA ANITA", near, false},                    // generic only
		{"COLEGIO COZUMEL", "PRIMARIA COZUMEL", lat + 0.001, false},                            // ~110 m apart
	}
	for _, c := range cases {
		if got := SameCampus(c.a, lat, lng, c.b, c.lat2, lng); got != c.want {
			t.Errorf("SameCampus(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestUnionLevels(t *testing.T) {
	if got := unionLevels("preescolar", "primaria,preescolar"); got != "preescolar,primaria" {
		t.Errorf("unionLevels = %q", got)
	}
}
