package siged

import "testing"

func TestParseAndByCCT(t *testing.T) {
	body := `{"Ccts":[
	{"cct":"14PPR0915Y","nombretur":"MATUTINO","nombrect":"NUEVA ESPAÑA","clavemunicipio":"120","alumnostotal":"295"},
	{"cct":"14PPR0915Y","nombretur":"VESPERTINO","nombrect":"NUEVA ESPAÑA","clavemunicipio":"120","alumnostotal":"105"},
	{"cct":"14PPR0038R","nombretur":"MATUTINO","nombrect":"CENTRO ESCOLAR TORREBLANCA","clavemunicipio":"120","alumnostotal":"183"}]}`
	rows, err := Parse([]byte(body))
	if err != nil || len(rows) != 3 {
		t.Fatalf("Parse = %d rows, %v", len(rows), err)
	}
	schools := ByCCT(rows)
	if len(schools) != 2 {
		t.Fatalf("ByCCT = %d schools, want 2", len(schools))
	}
	if schools[0].Students != 400 || schools[0].Shifts != 2 {
		t.Errorf("shifts not combined: %+v", schools[0])
	}
}

func TestParseEmptyBodyIsError(t *testing.T) {
	if _, err := Parse([]byte("  ")); err == nil {
		t.Error("empty body must be an error so the call is retried")
	}
	rows, err := Parse([]byte(`{"Ccts":[]}`))
	if err != nil || len(rows) != 0 {
		t.Errorf("empty list should be fine: %v, %v", rows, err)
	}
}
