package brief

import "testing"

func TestLintRemovesAndFlagsUnfinishedClaims(t *testing.T) {
	terms := []string{fold("recordatorios automáticos"), fold("desde WhatsApp")}
	b := Brief{
		Hook:          "Colegio con 600 alumnos.",
		DemoAsset:     "Portal: los papás ven tareas desde WhatsApp.",
		TalkingPoints: []string{"Cobranza con RECORDATORIOS AUTOMATICOS.", "Portal de familias para pagar en línea."},
	}
	removed, flags := Lint(&b, terms)
	if len(removed) != 1 || len(b.TalkingPoints) != 1 {
		t.Errorf("removed=%v kept=%v", removed, b.TalkingPoints)
	}
	if len(flags) != 1 || flags[0] != `demo_asset: "desde whatsapp"` {
		t.Errorf("flags = %v", flags)
	}
}
