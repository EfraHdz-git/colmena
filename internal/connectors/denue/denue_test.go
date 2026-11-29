package denue

import "testing"

func TestParseEmptyPage(t *testing.T) {
	recs, err := Parse([]byte(`"No hay resultados."`))
	if err != nil || len(recs) != 0 {
		t.Fatalf("Parse(empty) = %v, %v", recs, err)
	}
}

func TestParseRecords(t *testing.T) {
	body := `[{"Id":"9037622","Nombre":"ACADEMIA PIEDRA ANGULAR","CLASE_ACTIVIDAD_ID":"611121",
	"Estrato":"11 a 30 personas","Calle":"PASEO DEL IRIS","Num_Exterior":"45","CP":"45230",
	"Correo_e":"X@EXAMPLE.COM","Latitud":"20.60640330","Longitud":"-103.45116664"}]`
	recs, err := Parse([]byte(body))
	if err != nil || len(recs) != 1 {
		t.Fatalf("Parse = %v, %v", recs, err)
	}
	r := recs[0]
	if r.ID != "9037622" || r.ClassID != "611121" || r.PostalCode != "45230" {
		t.Errorf("unexpected record: %+v", r)
	}
}

func TestStaffMax(t *testing.T) {
	cases := map[string]int{
		"0 a 5 personas":     5,
		"11 a 30 personas":   30,
		"251 y más personas": 251,
		"":                   0,
	}
	for in, want := range cases {
		if got := StaffMax(in); got != want {
			t.Errorf("StaffMax(%q) = %d, want %d", in, got, want)
		}
	}
}
