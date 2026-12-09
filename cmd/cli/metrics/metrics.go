// Package metrics is waas metrics: recording deliveries with the WaaS UI or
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
		Short: "record deliveries with the WaaS UI or an endpoint of your own",
	}
	cmd.AddCommand(recordCmd(getCI))
	return cmd
}

func recordCmd(getCI func() ci.Context) *cobra.Command {
	var d metrics.Delivery
	var url, metricsURL, link, key, audience, result string
	cmd := &cobra.Command{
		Use:   "record",
		Short: "record one service's delivery",
		Long: `Records one service's delivery: a POST of JSON to the WaaS UI at --url (its
/api/record), or to --metrics-url as it is, an endpoint of your own;
one or the other, not both. It signs in as Authorization: Bearer with --key
when one is set; without one, with the CI's OIDC token for --audience
(default waas-ui):
$WAAS_API_ID_TOKEN when set (GitLab: an id_tokens entry), else the token
the CI gives (GitHub Actions: id-token: write). The commit, who
started the run, the commit's message and the run's id and page come from
the CI. Neither URL set: nothing is recorded. --result reads
the delivery from the file waas deliver --result wrote.

Where the delivery can be seen goes in the run's summary: --link, a template
filled from the delivery ({service}, {environment}, {status}, {image_tag},
{commit}, {run_id}), when set; else the link the endpoint answered with;
else the WaaS UI's page for the service.`,
		Example: `  waas metrics record --service api-staging --environment staging --status success --duration 95 --image-tag build-7-sha-abcdef0`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if result != "" {
				r, err := notify.ReadOne(result)
				if err != nil {
					return err
				}
				metrics.Fill(&d, r, cmd.Flags().Changed)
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
			rec, err := r.Record(cmd.Context(), d)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "📊 Recorded %s in %s: %s, %ds\n", d.Service, d.Environment, d.Status, d.Duration)
			if l := metrics.Link(link, url, rec, d); l != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "🔗 %s\n", l)
				if err := c.Summary(fmt.Sprintf("📊 [%s in %s](%s)", d.Service, d.Environment, l)); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "⚠️ The run's summary wasn't written: %v\n", err)
				}
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&d.Service, "service", "", "the service delivered")
	f.StringVar(&d.ServiceType, "service-type", "unknown", "the service's type")
	f.StringVar(&d.Environment, "environment", "", "the environment it was delivered to")
	f.StringVar(&d.Status, "status", "", "how the delivery ended: success or failure")
	f.IntVar(&d.Duration, "duration", 0, "how long it took, in seconds")
	f.StringVar(&d.ImageTag, "image-tag", "", "the image tag delivered")
	f.StringVar(&result, "result", "", "a delivery's result file (waas deliver --result): the service, environment, status, duration and tag, unless given")
	f.StringVar(&url, "url", env.Get(env.APIURL, ""), "the WaaS UI (default: $WAAS_API_URL)")
	f.StringVar(&metricsURL, "metrics-url", env.Get(env.MetricsURL, ""), "an endpoint of your own, POSTed to as it is, instead of the WaaS UI (default: $WAAS_METRICS_URL)")
	f.StringVar(&link, "link", env.Get(env.MetricsLink, ""), "where a recorded delivery can be seen, a template: {service}, {environment}, {status}, {image_tag}, {commit}, {run_id} (default: $WAAS_METRICS_LINK)")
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
