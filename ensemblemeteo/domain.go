package ensemblemeteo

import (
	"context"
	"fmt"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes the Open-Meteo ensemble API as a kit Domain: a driver that
// a multi-domain host (ant) enables with a single blank import,
//
//	import _ "github.com/tamnd/ensemblemeteo-cli/ensemblemeteo"
//
// The same Domain also builds the standalone ensemblemeteo binary (cli.NewApp),
// so the binary and a host share one source of truth.
func init() { kit.Register(Domain{}) }

// Domain is the ensemblemeteo driver. It carries no state.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against,
// and the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "ensemblemeteo",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "ensemblemeteo",
			Short:  "Probabilistic ensemble weather forecasts from Open-Meteo.",
			Long: `Probabilistic ensemble weather forecasts from Open-Meteo.

ensemblemeteo reads public Open-Meteo ensemble data over plain HTTPS, shapes it
into clean records with temperature mean, min, and max across all ensemble
members, and prints output that pipes into the rest of your tools. No API key,
nothing to run alongside it.`,
			Site: Host,
			Repo: "https://github.com/tamnd/ensemblemeteo-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	// forecast: list ensemble temperature forecasts for a location.
	kit.Handle(app, kit.OpMeta{
		Name:    "forecast",
		Group:   "read",
		List:    true,
		Summary: "Get ensemble temperature forecast for a location",
		URIType: "latlon",
	}, forecastOp)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.HTTP.Timeout = cfg.Timeout
	}
	return c, nil
}

// --- inputs ---

type forecastInput struct {
	Lat    float64 `kit:"flag" help:"latitude"`
	Lon    float64 `kit:"flag" help:"longitude"`
	Days   int     `kit:"flag" help:"forecast days (default 7)"`
	Model  string  `kit:"flag" help:"ensemble model (default gfs_seamless)"`
	Limit  int     `kit:"flag,inherit" help:"max results"`
	Client *Client `kit:"inject"`
}

// --- handlers ---

func forecastOp(ctx context.Context, in forecastInput, emit func(*EnsembleForecast) error) error {
	days := in.Days
	if days <= 0 {
		days = 7
	}
	model := in.Model
	if model == "" {
		model = "gfs_seamless"
	}

	records, err := in.Client.ForecastEnsemble(ctx, in.Lat, in.Lon, days, model)
	if err != nil {
		return mapErr(err)
	}

	limit := in.Limit
	for i := range records {
		if limit > 0 && i >= limit {
			break
		}
		if err := emit(&records[i]); err != nil {
			return err
		}
	}
	return nil
}

// --- Resolver: the URI-native string functions, pure and network-free ---

// Classify turns any accepted input into the canonical (type, id).
// Two floats separated by comma → ("latlon", input)
// else → ("query", input)
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("empty input")
	}
	parts := strings.SplitN(input, ",", 2)
	if len(parts) == 2 {
		var lat, lon float64
		if _, e1 := fmt.Sscanf(strings.TrimSpace(parts[0]), "%f", &lat); e1 == nil {
			if _, e2 := fmt.Sscanf(strings.TrimSpace(parts[1]), "%f", &lon); e2 == nil {
				return "latlon", input, nil
			}
		}
	}
	return "query", input, nil
}

// Locate is the inverse: the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "latlon":
		parts := strings.SplitN(id, ",", 2)
		if len(parts) != 2 {
			return "", errs.Usage("latlon id must be lat,lon: %q", id)
		}
		lat := strings.TrimSpace(parts[0])
		lon := strings.TrimSpace(parts[1])
		return fmt.Sprintf("https://%s/v1/ensemble?latitude=%s&longitude=%s", Host, lat, lon), nil
	default:
		return "", errs.Usage("ensemblemeteo has no resource type %q", uriType)
	}
}

// --- helpers ---

func mapErr(err error) error {
	return err
}
