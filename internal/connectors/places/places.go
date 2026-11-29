// Package places is a minimal client for Google Places API (New) Text Search.
// https://developers.google.com/maps/documentation/places/web-service/text-search
package places

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Endpoint is the Text Search (New) URL.
const Endpoint = "https://places.googleapis.com/v1/places:searchText"

// FieldMask lists the fields requested. Website, phone and rating fields put a
// call in a higher pricing tier; they are the reason the call is made.
const FieldMask = "places.id,places.displayName,places.formattedAddress,places.location," +
	"places.websiteUri,places.nationalPhoneNumber,places.rating,places.userRatingCount," +
	"places.businessStatus,places.googleMapsUri,places.types"

// SKU names the billing tier recorded in the usage ledger.
const SKU = "places.text_search.enterprise"

// Place is one search result.
type Place struct {
	ID          string `json:"id"`
	DisplayName struct {
		Text string `json:"text"`
	} `json:"displayName"`
	Address  string `json:"formattedAddress"`
	Location struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	} `json:"location"`
	Website        string   `json:"websiteUri"`
	Phone          string   `json:"nationalPhoneNumber"`
	Rating         float64  `json:"rating"`
	RatingCount    int      `json:"userRatingCount"`
	BusinessStatus string   `json:"businessStatus"`
	MapsURI        string   `json:"googleMapsUri"`
	Types          []string `json:"types"`
}

// Query is a text search biased to a circle around a point.
type Query struct {
	Text      string
	Latitude  float64
	Longitude float64
	RadiusM   float64
}

// Client calls Places API (New).
type Client struct {
	Key  string
	HTTP *http.Client
	URL  string
}

// New returns a client.
func New(key string) *Client {
	return &Client{Key: key, HTTP: &http.Client{Timeout: 30 * time.Second}, URL: Endpoint}
}

// Search runs one Text Search request and returns up to five places.
func (c *Client) Search(ctx context.Context, q Query) ([]Place, error) {
	if c.Key == "" {
		return nil, fmt.Errorf("places: missing key (set GOOGLE_PLACES_KEY)")
	}
	body, _ := json.Marshal(map[string]any{
		"textQuery":    q.Text,
		"languageCode": "es",
		"regionCode":   "MX",
		"pageSize":     5,
		"locationBias": map[string]any{"circle": map[string]any{
			"center": map[string]float64{"latitude": q.Latitude, "longitude": q.Longitude},
			"radius": q.RadiusM,
		}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", c.Key)
	req.Header.Set("X-Goog-FieldMask", FieldMask)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("places: request failed: %s", strings.ReplaceAll(err.Error(), c.Key, "<key>"))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		msg := string(raw)
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return nil, fmt.Errorf("places: HTTP %d: %s", resp.StatusCode, msg)
	}
	return Parse(raw)
}

// Parse decodes a Text Search response. No results is an empty object.
func Parse(raw []byte) ([]Place, error) {
	var out struct {
		Places []Place `json:"places"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("places: decode: %w", err)
	}
	return out.Places, nil
}
