package ensemblemeteo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// buildPayload produces a minimal Open-Meteo JSON response with the given
// times and member temperature series.
func buildPayload(times []string, members map[string][]float64) []byte {
	hourly := map[string]interface{}{"time": times}
	for suffix, vals := range members {
		key := "temperature_2m" + suffix
		iface := make([]interface{}, len(vals))
		for i, v := range vals {
			iface[i] = v
		}
		hourly[key] = iface
	}
	b, _ := json.Marshal(map[string]interface{}{
		"latitude":  52.52,
		"longitude": 13.41,
		"timezone":  "GMT",
		"hourly":    hourly,
	})
	return b
}

func newTestClient(baseURL string) *Client {
	c := NewClient()
	c.BaseURL = baseURL
	c.Rate = 0
	c.Retries = 3
	return c
}

func TestGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("request carried no User-Agent")
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := NewClient()
	c.Rate = 0

	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "ok" {
		t.Errorf("body = %q, want %q", body, "ok")
	}
}

func TestGetRetriesOn503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("recovered"))
	}))
	defer srv.Close()

	c := NewClient()
	c.Rate = 0
	c.Retries = 5

	start := time.Now()
	body, err := c.Get(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "recovered" {
		t.Errorf("body = %q after retries", body)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}

func TestForecastEnsembleTwoMembers(t *testing.T) {
	times := []string{"2026-06-14T00:00", "2026-06-14T01:00"}
	// control=10/12, member01=8/10, member02=12/14
	// hour0: mean=(10+8+12)/3=10, min=8, max=12
	// hour1: mean=(12+10+14)/3=12, min=10, max=14
	members := map[string][]float64{
		"":          {10.0, 12.0},
		"_member01": {8.0, 10.0},
		"_member02": {12.0, 14.0},
	}
	payload := buildPayload(times, members)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify required query params.
		q := r.URL.Query()
		if q.Get("hourly") != "temperature_2m" {
			t.Errorf("missing hourly=temperature_2m, got %q", q.Get("hourly"))
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	got, err := c.ForecastEnsemble(context.Background(), 52.52, 13.41, 1, "gfs_seamless")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}

	// hour 0
	r0 := got[0]
	if r0.Time != "2026-06-14T00:00" {
		t.Errorf("Time = %q, want 2026-06-14T00:00", r0.Time)
	}
	if r0.TempMin != 8.0 {
		t.Errorf("TempMin = %v, want 8.0", r0.TempMin)
	}
	if r0.TempMax != 12.0 {
		t.Errorf("TempMax = %v, want 12.0", r0.TempMax)
	}
	wantMean := (10.0 + 8.0 + 12.0) / 3.0
	if abs(r0.Temperature-wantMean) > 1e-9 {
		t.Errorf("Temperature = %v, want %v", r0.Temperature, wantMean)
	}

	// hour 1
	r1 := got[1]
	if r1.TempMin != 10.0 {
		t.Errorf("TempMin = %v, want 10.0", r1.TempMin)
	}
	if r1.TempMax != 14.0 {
		t.Errorf("TempMax = %v, want 14.0", r1.TempMax)
	}
	wantMean1 := (12.0 + 10.0 + 14.0) / 3.0
	if abs(r1.Temperature-wantMean1) > 1e-9 {
		t.Errorf("Temperature = %v, want %v", r1.Temperature, wantMean1)
	}
}

func TestForecastEnsembleControlOnly(t *testing.T) {
	// Single member (control run only): mean = control value.
	times := []string{"2026-06-14T00:00"}
	members := map[string][]float64{
		"": {15.5},
	}
	payload := buildPayload(times, members)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	c := newTestClient(srv.URL)
	got, err := c.ForecastEnsemble(context.Background(), 52.52, 13.41, 1, "gfs_seamless")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	if got[0].Temperature != 15.5 {
		t.Errorf("Temperature = %v, want 15.5", got[0].Temperature)
	}
	if got[0].TempMin != 15.5 {
		t.Errorf("TempMin = %v, want 15.5", got[0].TempMin)
	}
	if got[0].TempMax != 15.5 {
		t.Errorf("TempMax = %v, want 15.5", got[0].TempMax)
	}
}

func TestBackoff(t *testing.T) {
	cases := []struct {
		attempt int
		want    time.Duration
	}{
		{1, 500 * time.Millisecond},
		{2, 1000 * time.Millisecond},
		{10, 5 * time.Second},
	}
	for _, tc := range cases {
		got := backoff(tc.attempt)
		if got != tc.want {
			t.Errorf("backoff(%d) = %v, want %v", tc.attempt, got, tc.want)
		}
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
