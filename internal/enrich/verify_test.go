package enrich

import (
	"encoding/json"
	"testing"
)

func TestVerifyDropsWhatTheTextDoesNotSupport(t *testing.T) {
	text := "Mensaje de la Directora General, Mtra. María José Núñez.\n" +
		"Pagos: deposite en BBVA cuenta 0123 y envíe su comprobante por WhatsApp."
	crawled := []string{"direccion@colegio.mx", "info@colegio.mx"}
	var f facts
	_ = json.Unmarshal([]byte(`{
	  "emails":[{"address":"Direccion@colegio.mx","role":"direccion"},{"address":"rector@colegio.mx","role":"direccion"}],
	  "people":[{"name":"Maria Jose Nunez","role":"Directora General","decision_maker":true},
	            {"name":"Pedro Inventado","role":"Fundador","decision_maker":true}],
	  "payment_methods":["deposito_bancario"],
	  "payment_evidence":"deposite en BBVA cuenta 0123 y envíe su comprobante por WhatsApp",
	  "existing_platform":"","levels":["primaria"],"has_cafeteria":"desconocido",
	  "sells_uniforms":"desconocido","summary":"Colegio."}`), &f)

	v := Verify(f, text, crawled)

	if len(v.DroppedEmails) != 1 || v.DroppedEmails[0] != "rector@colegio.mx" {
		t.Errorf("invented email not dropped: %v", v.DroppedEmails)
	}
	if len(v.Emails) != 2 { // direccion@ (labeled) + info@ (crawled, general)
		t.Errorf("emails = %+v", v.Emails)
	}
	if len(v.People) != 1 || len(v.DroppedPeople) != 1 || v.DroppedPeople[0] != "Pedro Inventado" {
		t.Errorf("people = %+v dropped = %v", v.People, v.DroppedPeople)
	}
	if v.DroppedEvidence {
		t.Error("evidence quoted from the text should be kept (accent-insensitive)")
	}
	if addr, role := BestEmail(v); addr != "direccion@colegio.mx" || role != "direccion" {
		t.Errorf("BestEmail = %s %s", addr, role)
	}
}

func TestVerifyDropsInventedQuote(t *testing.T) {
	var f facts
	f.PaymentEvidence = "pago con tarjeta en línea"
	v := Verify(f, "Colegio con 50 años de historia.", nil)
	if !v.DroppedEvidence || v.PaymentEvidence != "" {
		t.Error("a quote not in the text must be dropped")
	}
}
