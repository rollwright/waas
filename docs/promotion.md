# Promotion

Deliver can promote instead of building: when production delivers code that staging already built, it copies staging's image to the production name and writes production's tag. It does so when the comparison between the commit staging's tag was built from and the commit being delivered lists no changed files; otherwise it builds. The plan gives the environment to promote from (`promote_from_environment`, `promote_from_domain`: the one before in `metadata.environments`); the workflow passes them to `deliver` as `promote_from_environment` and `promote_from_service` (each service's `delivery_name_from`: `<name>-<domain>`, the name alone without a domain), and `waas deliver --plan` reads them itself. It is on by default: the workflow's `promote` input turns it off for every service, and a service opts out with `"promote": false`. The source environment's image is read the way that environment is written, from its own `values`. Images must take their settings at runtime for this to be safe. With [image signing](signing.md), only an image with a valid signature is promoted.

The steps are commands, usable outside the actions:

```bash
waas promote decide --dir gitops --service api-staging --environment staging   # promote, tag, repository, reason
waas image copy europe-docker.pkg.dev/p/r/api-staging:build-12-sha-0bf6e22 \
                europe-docker.pkg.dev/p/r/api-production:build-12-sha-0bf6e22
```

`promote decide` compares the commits through GitHub's API inside GitHub Actions (`$WAAS_GITHUB_TOKEN`), and in the checkout with git elsewhere; `--compare` picks. `image copy` copies a multi-platform image whole, and inside one registry mounts the layers rather than pulling them.
