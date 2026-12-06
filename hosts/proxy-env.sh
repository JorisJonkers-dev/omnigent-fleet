# shellcheck shell=sh
# The package proxy settings, sourced by omnigent-fleet-host (for every session) and by
# hosts/setup.sh (for the worker account's own installs). Sourced, never run.
#
# proxy_env: when the worker account holds the package proxy key, export every package manager's
# settings for packages.jorisjonkers.dev and list them in OMNIGENT_RUNNER_ENV_PASSTHROUGH; set
# proxy_basic to the proxy URL with credentials, for Bundler's mirror. Returns 1 without a key.
# The key is the workstation key agent-kit setup writes; hosts/setup.sh copies it into the
# worker account at $XDG_CONFIG_HOME/jorisjonkers/packages-token.

# pass NAME...: let Omnigent sessions see these variables. Omnigent hands a session only an
# allowlist of its service's environment (PATH, HOME and a few more); every other name must be
# listed in OMNIGENT_RUNNER_ENV_PASSTHROUGH, Omnigent's own setting for that.
pass() {
  for name in "$@"; do
    OMNIGENT_RUNNER_ENV_PASSTHROUGH="${OMNIGENT_RUNNER_ENV_PASSTHROUGH:+$OMNIGENT_RUNNER_ENV_PASSTHROUGH,}$name"
  done
  export OMNIGENT_RUNNER_ENV_PASSTHROUGH
}

proxy_env() {
  proxy=packages.jorisjonkers.dev
  token="${XDG_CONFIG_HOME:-$HOME/.config}/jorisjonkers/packages-token"
  [ -s "$token" ] || return 1
  key=$(tr -d '[:space:]' <"$token")
  [ -n "$key" ] || return 1
  # The proxy's gate takes `Authorization: Basic base64(packages:<key>)` or `Bearer <key>`
  # (estate platform/packages/config/gate.yml). Sessions have a private home, so every setting
  # travels in the environment rather than in a netrc or an npmrc.
  proxy_basic="https://packages:$key@$proxy"
  export GOPROXY="$proxy_basic/go"
  export GOPRIVATE='github.com/JorisJonkers-dev/*'
  export PIP_INDEX_URL="$proxy_basic/pypi/simple/"
  export UV_DEFAULT_INDEX="$proxy_basic/pypi/simple/"
  export PIP_RETRIES=9 UV_HTTP_RETRIES=8 UV_HTTP_TIMEOUT=60
  # npm and mise's own npm fetcher send no credentials taken from a registry URL to the tarball
  # URLs, which the proxy answers with 401; both read a token from an npmrc. It sits next to the
  # key, readable by whoever can read the key, and is rewritten when the key changes.
  npmrc="$(dirname "$token")/npmrc"
  # The agent clients' scopes come from public npm, without the proxy's 7-day hold
  # (hosts/workers/mise.toml).
  want="registry=https://$proxy/npm/
//$proxy/npm/:_authToken=$key
@anthropic-ai:registry=https://registry.npmjs.org/
@openai:registry=https://registry.npmjs.org/
@earendil-works:registry=https://registry.npmjs.org/"
  if [ "$(cat "$npmrc" 2>/dev/null)" != "$want" ]; then
    (umask 077 && printf '%s\n' "$want" >"$npmrc.tmp" && mv "$npmrc.tmp" "$npmrc") 2>/dev/null || true
  fi
  export NPM_CONFIG_USERCONFIG="$npmrc"
  export NPM_CONFIG_REGISTRY="https://$proxy/npm/"
  export CARGO_REGISTRIES_JORISJONKERS_PACKAGES_INDEX="sparse+https://$proxy/cargo/"
  export CARGO_REGISTRIES_JORISJONKERS_PACKAGES_TOKEN="Bearer $key"
  # As the estate's CI sets it up: Cargo sends a token only for a named registry, with the
  # cargo:token provider, and crates.io is replaced by a source of the same name.
  export CARGO_REGISTRY_GLOBAL_CREDENTIAL_PROVIDERS=cargo:token
  export CARGO_SOURCE_CRATES_IO_REPLACE_WITH=jorisjonkers-packages
  export CARGO_SOURCE_JORISJONKERS_PACKAGES_REGISTRY="sparse+https://$proxy/cargo/"
  pass GOPROXY GOPRIVATE PIP_INDEX_URL UV_DEFAULT_INDEX PIP_RETRIES UV_HTTP_RETRIES UV_HTTP_TIMEOUT \
    NPM_CONFIG_REGISTRY NPM_CONFIG_USERCONFIG CARGO_REGISTRIES_JORISJONKERS_PACKAGES_INDEX \
    CARGO_REGISTRIES_JORISJONKERS_PACKAGES_TOKEN CARGO_REGISTRY_GLOBAL_CREDENTIAL_PROVIDERS \
    CARGO_SOURCE_CRATES_IO_REPLACE_WITH CARGO_SOURCE_JORISJONKERS_PACKAGES_REGISTRY \
    BUNDLE_MIRROR__HTTPS://RUBYGEMS__ORG/
}
