# Infrastructure

[`.github/workflows/iac-workflow-as-a-service.yml`](../.github/workflows/iac-workflow-as-a-service.yml) runs Terraform for a working directory:

- On a pull request: TFLint and tfsec, then `terraform plan`, the plan commented on the pull request, and a Checkov scan of the plan. Failed scans are posted to Slack, and a failed plan gets an AI explanation.
- After merge: `terraform apply`, with the result posted to Slack.
