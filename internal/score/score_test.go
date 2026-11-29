package score

import "testing"

func TestScoreStrongProspect(t *testing.T) {
	r := Score(Input{
		Students: 420, Levels: []string{"preescolar", "primaria"},
		PaymentMethods: []string{"deposito_bancario"}, HasDecisionMaker: true,
		HasEmail: true, BestEmailRole: "direccion", HasPhone: true, BusinessStatus: "OPERATIONAL",
	})
	// pain 30 + pay 20 + reach 20 + gap 15 + reuse 10
	if r.Total != 95 || r.Disqualified != "" || r.BuildGap != "ready" {
		t.Errorf("got %d %q %q: %s", r.Total, r.Disqualified, r.BuildGap, r.Reason())
	}
}

func TestScoreHasPlatformAndOnlinePayments(t *testing.T) {
	r := Score(Input{Students: 200, ExistingPlatform: "Algebraix",
		PaymentMethods: []string{"pago_en_linea"}, HasEmail: true, BestEmailRole: "general"})
	// pain 5 + pay 15 + reach 8 + gap 11 + reuse 8
	if r.Total != 47 {
		t.Errorf("got %d: %s", r.Total, r.Reason())
	}
}

func TestHardRules(t *testing.T) {
	if r := Score(Input{Students: 300, BusinessStatus: "CLOSED_PERMANENTLY"}); r.Disqualified != "BUSINESS_CLOSED" {
		t.Errorf("closed school not disqualified: %+v", r)
	}
	if r := Score(Input{Students: 90}); r.Disqualified != "TOO_SMALL" {
		t.Errorf("small school not disqualified: %+v", r)
	}
}

func TestScoreIsDeterministic(t *testing.T) {
	in := Input{Students: 350, Levels: []string{"primaria", "secundaria"}, HasPhone: true}
	if Score(in).Reason() != Score(in).Reason() {
		t.Error("same input must give the same score and reason")
	}
}
