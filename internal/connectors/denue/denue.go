// Package denue is a client for INEGI's DENUE API (national business directory).
// https://www.inegi.org.mx/servicios/api_denue.html
package denue

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

// BaseURL is the API root.
const BaseURL = "https://www.inegi.org.mx/app/api/denue/v1/consulta"

// PageSize is the number of records requested per call.
const PageSize = 1000

// Record is one establishment as returned by the API.
type Record struct {
	CLEE         string `json:"CLEE"`
	ID           string `json:"Id"`
	Name         string `json:"Nombre"`
	LegalName    string `json:"Razon_social"`
	Class        string `json:"Clase_actividad"`
	ClassID      string `json:"CLASE_ACTIVIDAD_ID"`
	Stratum      string `json:"Estrato"`
	Street       string `json:"Calle"`
	ExtNumber    string `json:"Num_Exterior"`
	IntNumber    string `json:"Num_Interior"`
	Colonia      string `json:"Colonia"`
	PostalCode   string `json:"CP"`
	Location     string `json:"Ubicacion"`
	Phone        string `json:"Telefono"`
	Email        string `json:"Correo_e"`
	Website      string `json:"Sitio_internet"`
	Longitude    string `json:"Longitud"`
	Latitude     string `json:"Latitud"`
	RegisteredOn string `json:"Fecha_Alta"`
}

// Client calls the DENUE API.
type Client struct {
	Token string
	HTTP  *http.Client
	Base  string
}

// New returns a client with sensible timeouts.
func New(token string) *Client {
	return &Client{Token: token, HTTP: &http.Client{Timeout: 90 * time.Second}, Base: BaseURL}
}

// SearchPage returns records from index `from` to `to` (1-based, inclusive) for
// one activity class in one municipality. An empty slice means no more records.
func (c *Client) SearchPage(ctx context.Context, state, municipality, class string, from, to int) ([]Record, []byte, error) {
	if c.Token == "" {
		return nil, nil, fmt.Errorf("denue: missing token (set DENUE_TOKEN)")
	}
	// BuscarAreaActEstr/{entidad}/{municipio}/{localidad}/{ageb}/{manzana}/{sector}/
	// {subsector}/{rama}/{clase}/{nombre}/{inicio}/{fin}/{id}/{estrato}/{token}
	url := fmt.Sprintf("%s/BuscarAreaActEstr/%s/%s/0/0/0/0/0/0/%s/0/%d/%d/0/0/%s",
		c.Base, state, municipality, class, from, to, c.Token)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("denue: request failed: %w", redact(err, c.Token))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("denue: HTTP %d", resp.StatusCode)
	}
	recs, err := Parse(body)
	return recs, body, err
}

// Parse decodes a response body. The API answers an empty page with a JSON
// string ("No hay resultados.") instead of an empty array.
func Parse(body []byte) ([]Record, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] == '"' {
		return nil, nil
	}
	var recs []Record
	if err := json.Unmarshal(trimmed, &recs); err != nil {
		return nil, fmt.Errorf("denue: decode: %w", err)
	}
	return recs, nil
}

// SearchAll pages through every record for a class in a municipality.
func (c *Client) SearchAll(ctx context.Context, state, municipality, class string) ([]Record, error) {
	var all []Record
	for from := 1; ; from += PageSize {
		recs, _, err := c.SearchPage(ctx, state, municipality, class, from, from+PageSize-1)
		if err != nil {
			return all, err
		}
		all = append(all, recs...)
		if len(recs) < PageSize {
			return all, nil
		}
	}
}

var stratumRe = regexp.MustCompile(`(\d+)\D+(\d+)`)

// StaffMax returns the upper bound of an "Estrato" label such as "11 a 30 personas".
// "251 y más personas" returns 251. Unknown labels return 0.
func StaffMax(stratum string) int {
	if m := stratumRe.FindStringSubmatch(stratum); m != nil {
		n, _ := strconv.Atoi(m[2])
		return n
	}
	if m := regexp.MustCompile(`\d+`).FindString(stratum); m != "" {
		n, _ := strconv.Atoi(m)
		return n
	}
	return 0
}

func redact(err error, token string) error {
	if token == "" {
		return err
	}
	return fmt.Errorf("%s", bytes.ReplaceAll([]byte(err.Error()), []byte(token), []byte("<token>")))
}
