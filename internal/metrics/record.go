package metrics

import (
	"context"
	"time"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/env"
)

// Settings are where deliveries are recorded and how WaaS signs in there.
type Settings struct {
	// URL is the WaaS UI; MetricsURL an endpoint of your own. One or the
	// other; neither, nothing is recorded.
	URL, MetricsURL string
	// Link is where a recorded delivery can be seen, a template; "" is the
	// endpoint's answer, else the WaaS UI's page.
	Link string
	// Key is the endpoint's key; "" sends the CI's OIDC token for Audience
	// (IDToken where the CI can't be asked for one).
	Key, Audience, IDToken string
}

// SettingsFromEnv are the settings $WAAS_API_URL, $WAAS_METRICS_URL,
// $WAAS_METRICS_LINK, $WAAS_API_KEY, $WAAS_API_AUDIENCE and
// $WAAS_API_ID_TOKEN give.
func SettingsFromEnv() Settings {
	return Settings{URL: env.Get(env.APIURL, ""), MetricsURL: env.Get(env.MetricsURL, ""), Link: env.Get(env.MetricsLink, ""),
		Key: env.Get(env.APIKey, ""), Audience: env.Get(env.APIAudience, ""), IDToken: env.Get(env.APIIDToken, "")}
}

// Record records d where s says, the run's commit, author, message and
// links filled in from c. It answers where the delivery can be seen, ""
// when nowhere; recorded is false when no endpoint is set.
func (s Settings) Record(ctx context.Context, c ci.Context, d Delivery) (link string, recorded bool, err error) {
	endpoint, err := Endpoint(s.URL, s.MetricsURL)
	if err != nil || endpoint == "" {
		return "", false, err
	}
	token, err := ci.ApiToken(ctx, c, s.Key, s.IDToken, s.Audience)
	if err != nil {
		return "", false, err
	}
	e := c.Event()
	d.Timestamp = Stamp(time.Now())
	d.Commit = Short(c.Commit())
	d.Author, d.TriggeredBy, d.Message = e.Actor, e.Actor, e.Message
	d.RunURL, d.RunID = e.URL, e.RunID
	rec, err := API{URL: endpoint, Token: token}.Record(ctx, d)
	if err != nil {
		return "", false, err
	}
	return Link(s.Link, s.URL, rec, d), true, nil
}
