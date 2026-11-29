// Package siged reads SEP's school catalog (SIGED), which lists every school
// (CCT) with enrollment and coordinates. The API is public but undocumented and
// intermittently drops connections, so calls are retried and validated.
// Search page: https://siged.sep.gob.mx/SIGED/escuelas.html
package siged

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// BaseURL is the API root used by the SIGED search page.
const BaseURL = "https://api.siged.sep.gob.mx/CoreServices/servicios"

// Levels (nivel) and control codes used by SIGED.
const (
	Preescolar = "4"
	Primaria   = "8"
	Privado    = "2"
)

// Municipality maps INEGI municipality codes (as used by DENUE) to SIGED's own
// codes for Jalisco's Guadalajara metro.
var Municipality = map[string]string{
	"039": "570", // Guadalajara
	"120": "651", // Zapopan
	"098": "629", // San Pedro Tlaquepaque
	"101": "632", // Tonalá
	"097": "628", // Tlajomulco de Zúñiga
	"070": "601", // El Salto
}

// Row is one school shift (CCT + turno). Numbers arrive as strings.
type Row struct {
	CCT          string `json:"cct"`
	Shift        string `json:"nombretur"`
	Name         string `json:"nombrect"`
	Level        string `json:"nivel"`
	Control      string `json:"control"`
	Municipality string `json:"clavemunicipio"` // INEGI code
	Street       string `json:"domicilio"`
	ExtNumber    string `json:"numext"`
	Colonia      string `json:"nombrecolonia"`
	PostalCode   string `json:"cp"`
	Website      string `json:"paginaweb"`
	Students     string `json:"alumnostotal"`
	Teachers     string `json:"docentestot"`
	Latitude     string `json:"latitud"`
	Longitude    string `json:"longitud"`
}

// StudentCount parses the enrollment field.
func (r Row) StudentCount() int {
	n, _ := strconv.Atoi(strings.TrimSpace(r.Students))
	return n
}

// Client calls SIGED.
type Client struct {
	HTTP    *http.Client
	Base    string
	Retries int
}

// New returns a client with retries enabled.
func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 90 * time.Second}, Base: BaseURL, Retries: 4}
}

// PrivateSchools lists private schools of one level in one municipality
// (INEGI code). Every returned row is checked to belong to that municipality.
func (c *Client) PrivateSchools(ctx context.Context, state, inegiMunicipality, level string) ([]Row, error) {
	sigedMun, ok := Municipality[inegiMunicipality]
	if !ok {
		return nil, fmt.Errorf("siged: no SIGED code for municipality %s", inegiMunicipality)
	}
	url := fmt.Sprintf("%s/escuela/selectCcts/cct=&turno=&tipoedu=&nivel=%s&subnivel=&control=%s"+
		"&subcontrol=&entidad=%s&municipio=%s&localidad=", c.Base, level, Privado, state, sigedMun)
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt*3) * time.Second):
			}
		}
		rows, err := c.fetch(ctx, url)
		if err != nil {
			lastErr = err
			continue
		}
		for _, r := range rows {
			if r.Municipality != inegiMunicipality {
				return nil, fmt.Errorf("siged: asked for %s, got a row for %s", inegiMunicipality, r.Municipality)
			}
		}
		return rows, nil
	}
	return nil, fmt.Errorf("siged: giving up after %d attempts: %w", c.Retries+1, lastErr)
}

func (c *Client) fetch(ctx context.Context, url string) ([]Row, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; colmena)")
	req.Header.Set("Referer", "https://siged.sep.gob.mx/SIGED/escuelas.html")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("siged: HTTP %d", resp.StatusCode)
	}
	return Parse(body)
}

// Parse decodes a selectCcts response. An empty body is an error (the API
// returns empty bodies when it fails), an empty list is not.
func Parse(body []byte) ([]Row, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, fmt.Errorf("siged: empty response")
	}
	var out struct {
		Ccts []Row `json:"Ccts"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("siged: decode: %w", err)
	}
	return out.Ccts, nil
}

// School is one CCT with its shifts combined.
type School struct {
	Row
	Students int
	Shifts   int
}

// ByCCT combines shift rows into one school per CCT, summing enrollment.
func ByCCT(rows []Row) []School {
	idx := map[string]int{}
	var out []School
	for _, r := range rows {
		if i, ok := idx[r.CCT]; ok {
			out[i].Students += r.StudentCount()
			out[i].Shifts++
			continue
		}
		idx[r.CCT] = len(out)
		out = append(out, School{Row: r, Students: r.StudentCount(), Shifts: 1})
	}
	return out
}
