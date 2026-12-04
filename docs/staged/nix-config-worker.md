# The desktop's worker account (nix-config)

The desktop runs workers as a dedicated user, so a sandboxed session that reads `$HOME` sees no
owner credentials, and its service runs without anyone logged in.

```nix
users.users.omnigent-worker = {
  isNormalUser = true;
  description = "Omnigent fleet worker";
  linger = true;   # the omnigent-host user service runs without a login session
  shell = pkgs.bashInteractive;
};
```

Then, as that user: install the clients `hosts/install.sh` asks for, run agent-kit setup so the
launchers and `agent-kit-secret` exist, and enrol the host as docs/runbook.md section 2 says.
Bubblewrap must be on the user's PATH for Omnigent's Linux sandbox.
