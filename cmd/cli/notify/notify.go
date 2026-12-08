// Package notify is waas notify: telling people how a run went.
package notify

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/env"
	"github.com/rollwright/waas/internal/notify"
)

// Command is waas notify. getCI is the CI the run is in.
func Command(getCI func() ci.Context) *cobra.Command {
	var m notify.Message
	var kind, status, results, webhook string
	var always bool
	var expect []string
	cmd := &cobra.Command{
		Use:   "notify",
		Short: "tell a Slack channel how a run went",
		Long: `Posts how a run went to the Slack incoming webhook --webhook (default:
$SLACK_WEBHOOK_URL): its --title (or the title of its --kind), --status
(success, failure, cancelled; anything else is skipped), the service and
environment, who started the run, and links to the commit and the run.

With --results, a directory of the results waas deploy --result wrote (the
files of a run's deploys, in subdirectories too), the notice is the run's:
a line for each service, failed when any deploy failed or --status (the
deploy job's own result) is failure, and sent only when something changed or
failed, unless --always. Outputs notification_sent. No webhook: nothing is
sent.`,
		Example: `  waas notify --kind terraform-apply --status failure
  waas notify --kind workload --results results/ --status "$DEPLOY_RESULT" --mention @channel`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c := getCI()
			out := cmd.OutOrStdout()
			if m.Title == "" {
				m.Title = notify.Title(kind)
			}
			m.Status = notify.Normal(status)
			if results != "" {
				rs, err := notify.Read(results)
				if err != nil {
					return err
				}
				run := notify.Overall(notify.Expect(rs, expect), status)
				m.Status, m.Services = run.Status, run.Lines
				if m.Environment == "" {
					m.Environment = run.Environment
				}
				if !run.Notify && !always {
					fmt.Fprintln(out, "ℹ️ Nothing changed and nothing failed: no notice")
					return c.Output([2]string{"notification_sent", "false"})
				}
			}
			if m.Service == "" {
				m.Service = c.Repository()
			}
			e := c.Event()
			m.Actor, m.RunURL, m.Commit, m.CommitURL = e.Actor, e.URL, c.Commit(), e.CommitURL
			var n notify.Notifier = notify.None{}
			if webhook != "" {
				n = notify.Slack{Webhook: webhook}
			}
			if _, off := n.(notify.None); off {
				fmt.Fprintln(out, "ℹ️ No webhook set: no notice sent")
				return c.Output([2]string{"notification_sent", "false"})
			}
			if err := n.Notify(cmd.Context(), m); err != nil {
				return err
			}
			fmt.Fprintln(out, "📣 Sent:", m.Headline())
			return c.Output([2]string{"notification_sent", "true"})
		},
	}
	f := cmd.Flags()
	f.StringVar(&kind, "kind", "", "what ran, for the title: workload, image-security-scan, static-code-analysis, quality-gate, security-scan, checkov or terraform-apply (others: Workflow)")
	f.StringVar(&m.Title, "title", "", "the title, over --kind's")
	f.StringVar(&status, "status", "", "how it ended: success, failure or cancelled; with --results, the deploy job's result")
	f.StringVar(&m.Service, "service", "", "the service (default: the repository's name)")
	f.StringVar(&m.Environment, "environment", "", "the environment (default with --results: the deploys', when they share one)")
	f.StringVar(&m.Mention, "mention", "", "who to call: @channel, @here, or a Slack user or group id")
	f.StringVar(&results, "results", "", "a directory of deploy results: notify for the whole run")
	f.StringSliceVar(&expect, "expect", nil, "with --results: the services that deploy; one without a result failed (for a CI that can't say a job failed)")
	f.BoolVar(&always, "always", false, "with --results: notify even when nothing changed and nothing failed")
	f.StringVar(&webhook, "webhook", "", "the Slack incoming webhook (default: $SLACK_WEBHOOK_URL)")
	cmd.PreRun = func(*cobra.Command, []string) {
		if webhook == "" {
			webhook = env.Get(env.SlackWebhook, "")
		}
	}
	return cmd
}
