package places

import "testing"

func TestParse(t *testing.T) {
	raw := `{"places":[{"id":"ChIJ123","displayName":{"text":"Colegio Cozumel"},
	"location":{"latitude":20.67,"longitude":-103.39},"websiteUri":"https://cozumel.edu.mx/",
	"nationalPhoneNumber":"33 1234 5678","rating":4.6,"userRatingCount":88,"businessStatus":"OPERATIONAL"}]}`
	ps, err := Parse([]byte(raw))
	if err != nil || len(ps) != 1 {
		t.Fatalf("Parse = %v, %v", ps, err)
	}
	p := ps[0]
	if p.DisplayName.Text != "Colegio Cozumel" || p.RatingCount != 88 || p.Website == "" {
		t.Errorf("unexpected place: %+v", p)
	}
}

func TestParseNoResults(t *testing.T) {
	ps, err := Parse([]byte(`{}`))
	if err != nil || len(ps) != 0 {
		t.Errorf("Parse({}) = %v, %v", ps, err)
	}
}
