// Package config loads runtime settings from the environment and an optional
// dotenv file (private/.env by default). Real environment variables win over the file.
package config

import (
	"bufio"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// Config holds the settings Colmena needs at runtime.
type Config struct {
	DBServer   string // SQL Server host, e.g. "localhost"
	DBName     string // database name, default "Colmena"
	DenueToken string // INEGI DENUE API token

	GooglePlacesKey  string // Places API (New) key, restricted to that API
	PlacesMonthlyCap int    // maximum Places calls per calendar month

	AWSRegion       string // Bedrock region
	Model           string // Bedrock model or inference profile id ("" = default)
	ModelMonthlyCap int    // maximum model calls per calendar month

	ProductContext string // path to the product description used by briefs (kept private)
	ClaimsLint     string // path to phrases briefs must not present as available
}

// Load reads the dotenv file at path (if present) and the process environment.
func Load(path string) (Config, error) {
	file, err := readDotenv(path)
	if err != nil {
		return Config{}, err
	}
	get := func(key, def string) string {
		if v, ok := os.LookupEnv(key); ok && v != "" {
			return v
		}
		if v, ok := file[key]; ok && v != "" {
			return v
		}
		return def
	}
	return Config{
		DBServer:         get("COLMENA_DB_SERVER", "localhost"),
		DBName:           get("COLMENA_DB_NAME", "Colmena"),
		DenueToken:       get("DENUE_TOKEN", ""),
		GooglePlacesKey:  get("GOOGLE_PLACES_KEY", ""),
		PlacesMonthlyCap: atoi(get("COLMENA_PLACES_MONTHLY_CAP", "900"), 900),
		AWSRegion:        get("AWS_REGION", "us-east-1"),
		Model:            get("COLMENA_MODEL", ""),
		ModelMonthlyCap:  atoi(get("COLMENA_MODEL_MONTHLY_CAP", "2000"), 2000),
		ProductContext:   get("COLMENA_PRODUCT_CONTEXT", "private/product_identity.md"),
		ClaimsLint:       get("COLMENA_CLAIMS_LINT", "private/claims_lint.txt"),
	}, nil
}

func atoi(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return def
	}
	return n
}

func readDotenv(path string) (map[string]string, error) {
	out := map[string]string{}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	return out, sc.Err()
}
