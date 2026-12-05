# Releasing

A release is a GitHub release tagged `v<version>`. Publishing one runs
[`.github/workflows/release.yml`](.github/workflows/release.yml), which:

- builds the extension and attaches `print-requests-<version>.tar.gz` and
  `checksums.txt` to the GitHub release, for installing by hand;
- has the [Prusa Plugin Marketplace](https://plugin-marketplace.prusa3d.com)'s
  builder build, sign and upload the same commit for review. Until the
  marketplace is set up (below), this step only builds and checks, and
  uploads nothing.

## Each release

1. Raise `version` in `module.yaml` and add the version to `CHANGELOG.md`.
2. If the portal changed, run `scripts/build.sh` and commit
   `internal/portal/static`. The marketplace's builder runs `go build` alone,
   so the portal ships as committed. `internal/portal/static/SOURCES` is the
   fingerprint of the sources it was built from, and CI fails while it is
   out of date.
3. Commit, push, and wait for CI.
4. Publish the release:

   ```bash
   gh release create v0.1.1 --title "0.1.1" --notes "What changed"
   ```

   A pre-release goes to the marketplace's beta channel.

## Setting up the marketplace, once

The marketplace builds from the public repository, so these steps only need
doing once, by a maintainer with a Prusa Account. The marketplace's guide is
[Publishing an extension from GitHub Actions](https://plugin-marketplace.prusa3d.com/docs/connect/github-actions).

1. **Become an author.** Sign in at the marketplace with a Prusa Account and
   set up an author profile.
2. **Make a signing key**, on your own computer:

   ```bash
   openssl genpkey -algorithm RSA -out private_key.pem -pkeyopt rsa_keygen_bits:2048
   openssl rsa -pubout -in private_key.pem -out public_key.pem
   ```

   Register `public_key.pem` under **Signing keys** in the author console. Keep
   `private_key.pem` in a password manager. Never commit it.
3. **Add a GitHub environment** named `release` (Settings → Environments) that
   only `v*` tags may deploy to, with required reviewers. Store the private key
   there:

   ```bash
   gh secret set PRUSA_CONNECT_EXTENSION_SIGNING_KEY --env release < private_key.pem
   ```

4. **Add a trusted publisher** under **Trusted publishing** in the author
   console:

   | Field | Value |
   | --- | --- |
   | Extension id | `com.github.aux.uf-cpe-design-lab.print-requests` |
   | Repository | `uf-cpe-design-lab/print-requests` |
   | Workflow | `release.yml` |
   | Environment | `release` |

5. **Switch publishing on:**

   ```bash
   gh variable set MARKETPLACE_PUBLISH --body true
   ```

The next release goes to the marketplace, where a person from Prusa reviews
it before it is listed. To send a release that is already on GitHub, re-run
its Release workflow from the Actions tab.
