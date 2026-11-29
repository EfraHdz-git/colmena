package enrich

import "github.com/EfraHdz-git/colmena/internal/llm"

// websiteSystem is the extraction prompt. It asks only for facts stated on the
// pages; the caller verifies every email and name against the crawled text.
const websiteSystem = `You extract facts about a private school in Mexico from the text of its website.
The pages are in Spanish (sometimes English). Report only what the text states. Never guess.

- emails: every email address that appears in the text, with the role it is for.
- people: named staff with their role as written (directora, director general, rector, fundador,
  administración, coordinación...). Mark decision_maker true only for owners, founders, rectors,
  general directors or school directors. Copy names exactly as written.
- payment_methods: how families pay tuition or fees, only if the text says so.
- payment_evidence: a short exact quote (under 200 characters) that shows how they pay, or "".
- existing_platform: the name of any school management or payment platform mentioned
  (for example a parent portal or app), or "".
- levels: school levels the text says it offers.
- has_cafeteria / sells_uniforms: "si" or "no" only when the text says so, else "desconocido".
- summary: one sentence in Spanish describing the school, from the text only.`

// websiteTool is the strict schema the model must fill.
var websiteTool = llm.Tool{
	Name:        "record_school_facts",
	Description: "Record facts stated on the school's website.",
	Properties: map[string]any{
		"emails": map[string]any{"type": "array", "items": object(map[string]any{
			"address": map[string]any{"type": "string"},
			"role": map[string]any{"type": "string", "enum": []string{
				"direccion", "administracion", "admisiones", "cobranza", "general", "otro"}},
		})},
		"people": map[string]any{"type": "array", "items": object(map[string]any{
			"name":           map[string]any{"type": "string"},
			"role":           map[string]any{"type": "string"},
			"decision_maker": map[string]any{"type": "boolean"},
		})},
		"payment_methods": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{
			"deposito_bancario", "transferencia_spei", "efectivo", "tarjeta_presencial",
			"pago_en_linea", "domiciliacion", "oxxo", "otro"}}},
		"payment_evidence":  map[string]any{"type": "string"},
		"existing_platform": map[string]any{"type": "string"},
		"levels": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{
			"maternal", "preescolar", "primaria", "secundaria", "preparatoria", "universidad"}}},
		"has_cafeteria":  map[string]any{"type": "string", "enum": []string{"si", "no", "desconocido"}},
		"sells_uniforms": map[string]any{"type": "string", "enum": []string{"si", "no", "desconocido"}},
		"summary":        map[string]any{"type": "string"},
	},
	Required: []string{"emails", "people", "payment_methods", "payment_evidence", "existing_platform",
		"levels", "has_cafeteria", "sells_uniforms", "summary"},
}

// object builds a strict nested object schema: all properties required, no extras.
func object(props map[string]any) map[string]any {
	req := make([]string, 0, len(props))
	for k := range props {
		req = append(req, k)
	}
	return map[string]any{"type": "object", "properties": props, "required": req, "additionalProperties": false}
}

// facts is the decoded tool input.
type facts struct {
	Emails []struct {
		Address string `json:"address"`
		Role    string `json:"role"`
	} `json:"emails"`
	People []struct {
		Name          string `json:"name"`
		Role          string `json:"role"`
		DecisionMaker bool   `json:"decision_maker"`
	} `json:"people"`
	PaymentMethods   []string `json:"payment_methods"`
	PaymentEvidence  string   `json:"payment_evidence"`
	ExistingPlatform string   `json:"existing_platform"`
	Levels           []string `json:"levels"`
	HasCafeteria     string   `json:"has_cafeteria"`
	SellsUniforms    string   `json:"sells_uniforms"`
	Summary          string   `json:"summary"`
}
