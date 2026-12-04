# A package proxy key for the fleet, and RubyGems (estate)

`*-implement` workers fetch dependencies through `packages.jorisjonkers.dev`. The proxy's gate
admits a request only with one of its API keys (`platform/packages/config/gate.yml`). The fleet
needs its own key, so it can be revoked without touching CI or workstations.

## In JorisJonkers-dev/estate, `platform/packages`

1. `packages.project.yml`: add `PACKAGES_KEY_FLEET` under `secret/data/packages-system/keys`,
   generated like the others (32 bytes, hex).
2. `env/proxy/base.env`: deliver it as `PACKAGES_KEY_FLEET`.
3. `config/gate.yml`: add `"PACKAGES_KEY_FLEET"` to `$keys`.
4. RubyGems: git-pkgs/proxy serves RubyGems with cooldown (its README's ecosystem table). Enable
   the `gem` ecosystem in `config/proxy.yaml`, add `PathPrefix(\`/gem/\`)` (or the path the proxy
   documents) to the gate's rule, and check `gem fetch rake` and `bundle install` through it.

Hex, pub.dev, NuGet, Composer and Conda are supported the same way and can follow when a
repository needs them.

## On each host (omnigent-fleet `hosts/install.sh`, once the key exists)

The worker account's secret store holds the key as `PACKAGES_KEY_FLEET`. The host service's
environment, which sandboxed sessions inherit, points each package manager at the proxy:

| Ecosystem | Setting |
|---|---|
| npm, pnpm | `NPM_CONFIG_REGISTRY=https://packages.jorisjonkers.dev/npm/` and `//packages.jorisjonkers.dev/npm/:_authToken` |
| pip, uv | `PIP_INDEX_URL` and `UV_INDEX_URL=https://packages:<key>@packages.jorisjonkers.dev/pypi/simple/` |
| Go | `GOPROXY=https://packages:<key>@packages.jorisjonkers.dev/go/`, `GOSUMDB` unchanged |
| Cargo | `CARGO_REGISTRIES_JORISJONKERS_PACKAGES_INDEX=sparse+https://packages.jorisjonkers.dev/cargo/`, its token, and `source.crates-io.replace-with` in the worker's Cargo config |
| Maven, Gradle | the init script `packages-proxy.init.gradle.kts` from repo-template, and a Maven mirror in `~/.m2/settings.xml` |
| RubyGems | `BUNDLE_MIRROR__HTTPS://RUBYGEMS__ORG/=https://packages:<key>@packages.jorisjonkers.dev/gem/` once step 4 is done |

The key reaches the sandbox as an environment value. It grants reads of public packages only, so
that is accepted; Omnigent's secretless credential proxy works only for Codex and Claude SDK
workers today (`docs/AGENT_YAML_SPEC.md`, "Secretless credential proxy").
