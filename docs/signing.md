# Image signing

`metadata.signing` signs every image WaaS builds or promotes, with [cosign](https://github.com/sigstore/cosign), by digest:

```json
"metadata": { "signing": { "keyless": { "enabled": true } } }
```

- **Keyless** signs with the delivery workflow's GitHub identity; no key to keep. `enabled` alone is the common case: a signature is trusted when a GitHub Actions workflow made it in the same repository. `identity` (a regular expression of the signing workflows) and `issuer` narrow it. Each signature is recorded in Sigstore's public transparency log, with the image digest and the repository and workflow names; for private repositories, prefer a key.
- **A key** (`{ "key": "gcpkms://projects/<p>/locations/<l>/keyRings/<r>/cryptoKeys/<k>" }`, or any cosign key reference) keeps signatures in the registry, with nothing in a public log. The delivery job's credentials need to sign with it.

Without `metadata.signing`, nothing is signed. Keyless signing needs `id-token: write` in the calling workflow, as in the example under [Use it](start.md#add-the-workflow).

`waas image sign` and `waas image verify` do it, from any CI or a laptop; cosign 2.6 or later must be installed:

```bash
waas image sign   reg.example/shop/api:build-12-sha-0bf6e22 --key gcpkms://…        # or a key file, its password in COSIGN_PASSWORD
waas image verify reg.example/shop/api:build-12-sha-0bf6e22 --key cosign.pub
waas image verify reg.example/shop/api:build-12-sha-0bf6e22 --keyless \
  --identity '^https://gitlab.com/shop/' --issuer https://gitlab.com
```

Both resolve the tag to its digest first. Keyless signing takes the CI's OIDC identity as cosign finds it: in GitHub Actions the job's token, anywhere else `SIGSTORE_ID_TOKEN` (in GitLab, an `id_tokens` entry with the audience `sigstore`). `verify` fails on an image without a valid signature; `--no-fail` outputs `verified=false` instead, for the caller to decide.

How the chain holds:

1. **Build and sign.** An image is signed before its tag is written to the GitOps repository: an image that can't be signed never lands.
2. **Promotion verifies before it lands.** A promotion checks the source image's signature before copying it, and signs the copy. An image without a valid signature, such as one built before signing was turned on, is not promoted: it is built again, and signed.
3. **The cluster verifies what it runs.** From the GitOps repository to the cluster, any admission controller that reads cosign signatures can refuse unsigned images: Kyverno's `verifyImages`, Sigstore's policy-controller, or another of your choice, with the same key or identity.
