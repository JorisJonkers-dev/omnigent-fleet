# The `omnigent` OIDC client (auth-api)

The same shape as the `grimoire` client (auth-api#86): a confidential client that also sends PKCE.

- Client id `omnigent`; secret from `auth.clients.omnigent.secret`, with no fallback. Without a
  real secret the client is not registered at all.
- Authentication methods `client_secret_basic` and `client_secret_post` (Omnigent uses post; it refuses basic); grants
  `authorization_code` and `refresh_token`.
- Redirect URIs `https://omnigent.jorisjonkers.dev/auth/callback` and the `.test` equivalent.
  Nothing else: the desktop and mobile apps' callbacks go through the server
  ([clients.md](../clients.md)).
- Scopes `openid profile email`.
- A new service permission `OMNIGENT`, checked at the authorize endpoint, so only accounts with
  the grant can sign in. Give it to the owner's account only.

Rollout: auth-api's own Vault template gains `AUTH_CLIENTS_OMNIGENT_SECRET`; the same value goes
to `secret/data/omnigent/omnigent#oidc_client_secret`. The order of the two releases does not
matter.
