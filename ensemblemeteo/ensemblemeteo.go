// Package ensemblemeteo is the library behind the ensemblemeteo command line:
// the HTTP client, request shaping, and the typed data models for the
// Open-Meteo Ensemble Weather Forecast API (probabilistic forecasts).
//
// The Client here is the spine every command shares. It sets a real
// User-Agent, paces requests so a busy session stays polite, and retries the
// transient failures (429 and 5xx) that any public API throws under load.
package ensemblemeteo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultUserAgent identifies the client to Open-Meteo.
const DefaultUserAgent = "ensemblemeteo/dev (+https://github.com/tamnd/ensemblemeteo-cli)"

// Host is the ensemble API host.
const Host = "ensemble-api.open-meteo.com"

// Config holds the tunable knobs for the client.
type Config struct {
	BaseURL string
	Rate    time.Duration
	Retries int
	Timeout time.Duration
}

// DefaultConfig returns sensible defaults for the Open-Meteo ensemble API.
func DefaultConfig() Config {
	return Config{
		BaseURL: "https://ensemble-api.open-meteo.com",
		Rate:    0,
		Retries: 3,
		Timeout: 30 * time.Second,
	}
}

// Client talks to the Open-Meteo ensemble API over HTTP.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	BaseURL   string
	// Rate is the minimum gap between requests. Zero means no pacing.
	Rate    time.Duration
	Retries int

	last time.Time
}

// NewClient returns a Client with the default config.
func NewClient() *Client {
	cfg := DefaultConfig()
	return &Client{
		HTTP:      &http.Client{Timeout: cfg.Timeout},
		UserAgent: DefaultUserAgent,
		BaseURL:   cfg.BaseURL,
		Rate:      cfg.Rate,
		Retries:   cfg.Retries,
	}
}

// EnsembleForecast holds computed statistics for one time step across all
// ensemble members.
type EnsembleForecast struct {
	Time        string  `kit:"id" json:"time"`
	Temperature float64 `json:"temperature"` // mean of all members
	TempMin     float64 `json:"temp_min"`    // min across members
	TempMax     float64 `json:"temp_max"`    // max across members
}

// wireEnsembleResponse is the raw Open-Meteo JSON shape.
type wireEnsembleResponse struct {
	Latitude  float64                `json:"latitude"`
	Longitude float64                `json:"longitude"`
	Hourly    map[string]interface{} `json:"hourly"`
}

// ForecastEnsemble fetches the ensemble forecast and returns per-hour records
// with temperature mean, min, and max across all ensemble members.
func (c *Client) ForecastEnsemble(ctx context.Context, lat, lon float64, days int, model string) ([]EnsembleForecast, error) {
	u, err := url.Parse(c.BaseURL + "/v1/ensemble")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("latitude", fmt.Sprintf("%g", lat))
	q.Set("longitude", fmt.Sprintf("%g", lon))
	q.Set("hourly", "temperature_2m")
	q.Set("models", model)
	q.Set("forecast_days", fmt.Sprintf("%d", days))
	u.RawQuery = q.Encode()

	body, err := c.Get(ctx, u.String())
	if err != nil {
		return nil, err
	}

	var wire wireEnsembleResponse
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return parseEnsemble(wire.Hourly)
}

// parseEnsemble processes the hourly map into EnsembleForecast records.
func parseEnsemble(hourly map[string]interface{}) ([]EnsembleForecast, error) {
	if hourly == nil {
		return nil, fmt.Errorf("no hourly data in response")
	}

	// Extract time slice.
	rawTimes, ok := hourly["time"]
	if !ok {
		return nil, fmt.Errorf("missing time field")
	}
	timesIface, ok := rawTimes.([]interface{})
	if !ok {
		return nil, fmt.Errorf("unexpected time type")
	}
	times := make([]string, len(timesIface))
	for i, v := range timesIface {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("unexpected time entry type at index %d", i)
		}
		times[i] = s
	}

	// Collect all temperature_2m* keys (control + members).
	var tempKeys []string
	for k := range hourly {
		if strings.HasPrefix(k, "temperature_2m") {
			tempKeys = append(tempKeys, k)
		}
	}
	if len(tempKeys) == 0 {
		return nil, fmt.Errorf("no temperature_2m fields in response")
	}

	// Pre-parse all temperature series.
	series := make([][]float64, len(tempKeys))
	for ki, k := range tempKeys {
		rawVals, ok := hourly[k]
		if !ok {
			continue
		}
		valsIface, ok := rawVals.([]interface{})
		if !ok {
			continue
		}
		series[ki] = make([]float64, len(valsIface))
		for i, v := range valsIface {
			switch n := v.(type) {
			case float64:
				series[ki][i] = n
			case nil:
				series[ki][i] = 0
			}
		}
	}

	out := make([]EnsembleForecast, len(times))
	for i, t := range times {
		var sum, mn, mx float64
		first := true
		for _, s := range series {
			if i >= len(s) {
				continue
			}
			v := s[i]
			sum += v
			if first || v < mn {
				mn = v
			}
			if first || v > mx {
				mx = v
			}
			first = false
		}
		n := float64(len(series))
		if n == 0 {
			n = 1
		}
		out[i] = EnsembleForecast{
			Time:        t,
			Temperature: sum / n,
			TempMin:     mn,
			TempMax:     mx,
		}
	}
	return out, nil
}

// Get fetches url and returns the response body. It paces and retries according
// to the client's settings.
func (c *Client) Get(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, rawURL)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", rawURL, lastErr)
}

func (c *Client) do(ctx context.Context, rawURL string) (body []byte, retry bool, err error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.Rate <= 0 {
		return
	}
	if wait := c.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}
