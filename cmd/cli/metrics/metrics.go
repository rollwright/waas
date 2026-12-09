// Package metrics is waas metrics: recording deployments with the WaaS UI or
// an endpoint of your own.
package metrics

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/env"
	"github.com/rollwright/waas/internal/metrics"
	"github.com/rollwright/waas/internal/notify"
)

// Command is waas metrics. getCI is the CI the run is in.
func Command(getCI func() ci.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "metrics",
		Short: "record deployments with the WaaS UI or an endpoint of your own",
	}
	cmd.AddCommand(recordCmd(getCI))
	return cmd
}

func recordCmd(getCI func() ci.Context) *cobra.Command {
	var d metrics.Deployment
	var url, metricsURL, key, audience, result string
	cmd := &cobra.Command{
		Use:   "record",
		Short: "record one service's deploy",
		Long: `Records one service's deploy: a POST of JSON to the WaaS UI at --url (its
/api/deployments), or to --metrics-url as it is, an endpoint of your own;
one or the other, not both. It signs in as Authorization: Bearer with --key
when one is set; without one, with the CI's OIDC token for --audience
(default waas-ui):
$WAAS_API_ID_TOKEN when set (GitLab: an id_tokens entry), else the token
the CI gives (GitHub Actions: id-token: write). The commit, who
started the run, the commit's message and the run's id and page come from
the CI. Neither URL set: nothing is recorded. --result reads
the deploy from the file waas deploy --result wrote.`,
		Example: `  waas metrics record --service api-staging --environment staging --status success --duration 95 --image-tag build-7-sha-abcdef0`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if result != "" {
				r, err := notify.ReadOne(result)
				if err != nil {
					return err
				}
				fill(cmd, &d, r)
			}
			if d.Service == "" || d.Environment == "" || d.Status == "" {
				return fmt.Errorf("metrics record: --service, --environment and --status are needed, or --result")
			}
			endpoint, err := metrics.Endpoint(url, metricsURL)
			if err != nil {
				return err
			}
			if endpoint == "" {
				fmt.Fprintln(cmd.OutOrStdout(), "ℹ️ No WaaS UI nor metrics URL set: nothing recorded")
				return nil
			}
			c := getCI()
			token, err := ci.ApiToken(cmd.Context(), c, key, env.Get(env.APIIDToken, ""), audience)
			if err != nil {
				return err
			}
			r := metrics.API{URL: endpoint, Token: token}
			e := c.Event()
			d.Timestamp = metrics.Stamp(time.Now())
			d.Commit = metrics.Short(c.Commit())
			d.Author, d.TriggeredBy, d.Message = e.Actor, e.Actor, e.Message
			d.RunURL, d.RunID = e.URL, e.RunID
			if err := r.Record(cmd.Context(), d); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "📊 Recorded %s in %s: %s, %ds\n", d.Service, d.Environment, d.Status, d.Duration)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&d.Service, "service", "", "the service deployed")
	f.StringVar(&d.ServiceType, "service-type", "unknown", "the service's type")
	f.StringVar(&d.Environment, "environment", "", "the environment it was deployed to")
	f.StringVar(&d.Status, "status", "", "how the deploy ended: success or failure")
	f.IntVar(&d.Duration, "duration", 0, "how long it took, in seconds")
	f.StringVar(&d.ImageTag, "image-tag", "", "the image tag deployed")
	f.StringVar(&result, "result", "", "a deploy's result file (waas deploy --result): the service, environment, status, duration and tag, unless given")
	f.StringVar(&url, "url", env.Get(env.APIURL, ""), "the WaaS UI (default: $WAAS_API_URL)")
	f.StringVar(&metricsURL, "metrics-url", env.Get(env.MetricsURL, ""), "an endpoint of your own, POSTed to as it is, instead of the WaaS UI (default: $WAAS_METRICS_URL)")
	f.StringVar(&key, "key", "", "the endpoint's key (default: $WAAS_API_KEY); without one, the CI's OIDC token is sent")
	f.StringVar(&audience, "audience", "", "the audience of the OIDC token sent (default: $WAAS_API_AUDIENCE, else waas-ui)")
	cmd.PreRun = func(*cobra.Command, []string) {
		if key == "" {
			key = env.Get(env.APIKey, "")
		}
		if audience == "" {
			audience = env.Get(env.APIAudience, "")
		}
	}
	return cmd
}

// fill sets each field of d whose flag wasn't given from the result r.
func fill(cmd *cobra.Command, d *metrics.Deployment, r notify.Result) {
	given := cmd.Flags().Changed
	if !given("service") {
		d.Service = r.Service
	}
	if !given("environment") {
		d.Environment = r.Environment
	}
	if !given("status") {
		d.Status = r.Status
	}
	if !given("image-tag") {
		d.ImageTag = r.Tag
	}
	if !given("duration") {
		d.Duration = r.Duration
	}
	d.Outcome = r.Outcome
	if !given("service-type") && r.ServiceType != "" {
		d.ServiceType = r.ServiceType
	}
}
