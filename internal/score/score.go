// Package score applies the qualification rubric. Scoring is deterministic: the
// same facts always give the same score, and every point carries a reason code,
// so a founder can see exactly why an account was or was not qualified.
package score

import (
	"fmt"
	"sort"
	"strings"
)

// Version identifies the rubric; it is stored with every score.
const Version = "score.school.v1"

// Threshold is the minimum total for the core track.
const Threshold = 70

// Input is what the rubric reads about one school.
type Input struct {
	Students         int
	Levels           []string // from website and SEP: maternal, preescolar, primaria, secundaria, ...
	PaymentMethods   []string // signals from the website
	ExistingPlatform string
	HasDecisionMaker bool
	HasEmail         bool
	BestEmailRole    string // direccion, administracion, admisiones, cobranza, general
	HasPhone         bool
	BusinessStatus   string
}

// Point is one scored item.
type Point struct {
	Dimension string `json:"dimension"`
	Code      string `json:"code"`
	Points    int    `json:"points"`
}

// Result is the score with its explanation.
type Result struct {
	Version      string  `json:"version"`
	Total        int     `json:"total"`
	Points       []Point `json:"points"`
	Disqualified string  `json:"disqualified,omitempty"` // hard-rule reason, if any
	BuildGap     string  `json:"build_gap"`              // ready, small_build
}

// Max points per dimension.
var caps = map[string]int{"pain": 30, "ability_to_pay": 25, "reachability": 20, "build_gap": 15, "reusability": 10}

// Score applies the rubric.
func Score(in Input) Result {
	r := Result{Version: Version}
	add := func(dim, code string, pts int) { r.Points = append(r.Points, Point{dim, code, pts}) }

	// Hard rules first.
	switch {
	case strings.HasPrefix(in.BusinessStatus, "CLOSED"):
		r.Disqualified = "BUSINESS_CLOSED"
	case in.Students < 150:
		r.Disqualified = "TOO_SMALL"
	case in.Students > 1000:
		r.Disqualified = "TOO_LARGE_FOR_CORE"
	}

	// Pain: no platform and no online payment are the visible signs.
	if strings.TrimSpace(in.ExistingPlatform) == "" {
		add("pain", "NO_PLATFORM_MENTIONED", 20)
	} else {
		add("pain", "HAS_PLATFORM", 5)
	}
	switch {
	case has(in.PaymentMethods, "pago_en_linea", "domiciliacion"):
		add("pain", "PAYS_ONLINE_ALREADY", 0)
	case has(in.PaymentMethods, "deposito_bancario", "efectivo", "transferencia_spei"):
		add("pain", "PAYS_BY_DEPOSIT_OR_CASH", 10)
	default:
		add("pain", "PAYMENT_METHOD_UNKNOWN", 5)
	}

	// Ability to pay: enrollment sets the subscription tier.
	switch {
	case in.Students > 500:
		add("ability_to_pay", "STUDENTS_501_1000", 25)
	case in.Students > 300:
		add("ability_to_pay", "STUDENTS_301_500", 20)
	default:
		add("ability_to_pay", "STUDENTS_150_300", 15)
	}

	// Reachability: a named decision-maker and a real address.
	if in.HasDecisionMaker {
		add("reachability", "DECISION_MAKER_NAMED", 8)
	}
	if in.HasEmail {
		add("reachability", "HAS_EMAIL", 8)
		if in.BestEmailRole == "direccion" || in.BestEmailRole == "administracion" {
			add("reachability", "EMAIL_REACHES_OFFICE", 2)
		}
	}
	if in.HasPhone {
		add("reachability", "HAS_PHONE", 2)
	}

	// Build gap and reusability: levels the product serves today.
	upper := has(in.Levels, "secundaria", "preparatoria", "universidad")
	switch {
	case len(in.Levels) == 0:
		add("build_gap", "LEVELS_UNKNOWN", 11)
		add("reusability", "LEVELS_UNKNOWN", 8)
		r.BuildGap = "ready"
	case upper:
		add("build_gap", "NEEDS_UPPER_LEVELS", 6)
		add("reusability", "UPPER_LEVELS_COMMON", 8)
		r.BuildGap = "small_build"
	default:
		add("build_gap", "LEVELS_SUPPORTED", 15)
		add("reusability", "NO_ADAPTATION", 10)
		r.BuildGap = "ready"
	}

	per := map[string]int{}
	for _, p := range r.Points {
		per[p.Dimension] += p.Points
	}
	for dim, v := range per {
		if v > caps[dim] {
			v = caps[dim]
		}
		r.Total += v
	}
	return r
}

// Reason is a one-line explanation for the approval inbox.
func (r Result) Reason() string {
	if r.Disqualified != "" {
		return "disqualified: " + r.Disqualified
	}
	codes := make([]string, 0, len(r.Points))
	for _, p := range r.Points {
		if p.Points > 0 {
			codes = append(codes, fmt.Sprintf("%s+%d", strings.ToLower(p.Code), p.Points))
		}
	}
	sort.Strings(codes)
	return fmt.Sprintf("%d: %s", r.Total, strings.Join(codes, ", "))
}

func has(list []string, any ...string) bool {
	for _, v := range list {
		for _, a := range any {
			if v == a {
				return true
			}
		}
	}
	return false
}
