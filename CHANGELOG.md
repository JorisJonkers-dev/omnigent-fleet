# Changelog

## [0.4.0](https://github.com/JorisJonkers-dev/omnigent-fleet/compare/v0.3.0...v0.4.0) (2026-12-31)


### Features

* **vibe:** start on Mistral 5 Flash with its highest thinking level ([#127](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/127)) ([55d7273](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/55d7273e6aebb82b568f8b85525b91ab38f283ff))


### Bug Fixes

* **vibe:** start in a sandbox that denies the account's skills ([#129](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/129)) ([5049308](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/5049308037b13c0030091c4a52c92f4fa8966ace))

## [0.3.0](https://github.com/JorisJonkers-dev/omnigent-fleet/compare/v0.2.0...v0.3.0) (2026-12-29)


### Features

* **server:** list Vibe among the harnesses of the web UI ([#126](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/126)) ([9378f89](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/9378f89f6572bb2b420fb4677ae5eec6277773ea))
* **vibe:** run the Vibe plans straight at Mistral, and add a coordinator on Vibe ([#121](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/121)) ([1f38f74](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/1f38f7460e5edea1727d0cd248fc25df09a4d7a6))


### Bug Fixes

* **vibe:** let the coordinator start workers, and keep the worker's git identity ([#125](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/125)) ([8f88d47](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/8f88d4754d3c2765051872146065747106c0d20e))
* **vibe:** start on macOS, where the sandbox refuses a here-document ([#124](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/124)) ([470ed0d](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/470ed0d4e401937da4f80697e758dee18f37f02a))

## [0.2.0](https://github.com/JorisJonkers-dev/omnigent-fleet/compare/v0.1.2...v0.2.0) (2026-12-13)


### Features

* **build-cgroup:** report memory pressure and kills to the journal ([#76](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/76)) ([29ffcae](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/29ffcae4c4b82b3026d500fedfeed9d619526c44))
* delegate through Omnigent's own sub-agents instead of omnifleet dispatch ([#17](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/17)) ([3100f46](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/3100f46eb74b0cbeb45843339589f3ed820567e0))
* **hosts:** every session, sandboxed workers included, builds Rust through one shared mbx cache ([#89](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/89)) ([085ff80](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/085ff80b39e4a3058e9c6f7b92f596e13cec0329))
* **hosts:** install every host client and toolchain without manual steps ([#13](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/13)) ([608bcd4](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/608bcd4120994c44d5102532877d761c2905b60a))
* **hosts:** keep the worker's agent clients current, from public npm and pypi.org ([#33](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/33)) ([6916708](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/6916708d4760043509f0ab796608e353f0a61ed0))
* **hosts:** keep worker sessions to crates at least 7 days old ([#103](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/103)) ([8ab7c4c](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/8ab7c4c37f191bd72f0d3e41393c1e441e0dc418))
* **hosts:** one command sets a host up, agent-kit setup included ([#98](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/98)) ([85617e6](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/85617e69b8b1f89d3ed6d6b3d87cadb60f18111f))
* **hosts:** one setup script for the worker account, OpenCode through LiteLLM, history migration ([#22](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/22)) ([95f6bdb](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/95f6bdbe0b84ae42488e801d8a6e50d773033b9f))
* **hosts:** prefilled links for the worker's GitHub tokens ([#25](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/25)) ([b121749](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/b121749955c3602def3c25b10e5f5df40f396660))
* **hosts:** provision host keys through agent-kit setup, the package proxy for workers, and free rungs on Zen ([#9](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/9)) ([5cc14df](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/5cc14df859ea6abb9bd17b3793b70860d4251b1f))
* **hosts:** register the fleet's agents in the bootstrap, and read the server's agents and host status as Omnigent 0.24 reports them ([#15](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/15)) ([13bca8e](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/13bca8eaafa48ec8d491d4d28c5c51f71cc1dd85))
* **hosts:** run Omnigent as a separate worker account, never as the owner ([#20](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/20)) ([6fc0419](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/6fc0419ccff619c9128b5d0245bca987223735c3))
* **hosts:** sign omnifleet in with the stored omnigent login and record the host id ([#14](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/14)) ([e883841](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/e883841b6883ce778f3fa2ad089207b0880fd89b))
* **hosts:** size mbx's scheduler from the builds cgroup's ceiling ([#92](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/92)) ([e24d935](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/e24d935c08abb9f682ac4e9cc6e0ac2b35106c5c))
* **hosts:** weekly disk sweep of stale Cargo build output, with a report of idle worktrees ([#86](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/86)) ([2283c92](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/2283c92bd5c7718db97ac19587e7c4708f2f5993))
* **hosts:** zword on the workers, with its store and import root shared by every sandbox ([#100](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/100)) ([c6ac486](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/c6ac48632834fd4b7e9c40fb7d6e5316ba58b699))
* install worker packages from the public registries ([#93](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/93)) ([69250e0](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/69250e0f7d88e57b7beb45bcdeb81b4932a466e9))
* **migrate:** copy the owner's clones, and the worktrees that hold work, into the worker account ([#30](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/30)) ([f9caf4e](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/f9caf4ed1afeaec39825906545e9dc338f123b1c))
* **policy:** Pi runs on the free pool; the Mistral API is Vibe's last fallback ([#41](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/41)) ([f533ec3](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/f533ec38bcc1fcb8eb6429e94d4d5ae062ba39d7))
* **policy:** run the full GLM and hy4-flash on OpenCode Go, after Vibe ([#52](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/52)) ([37062d1](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/37062d19f601eb9012f659d12aab72a8f64454ff))
* **routing:** free first for public work, every role on every harness ([#42](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/42)) ([b7f07cb](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/b7f07cbe4b45452c5eaa4e47bc520e144c9468ad))
* **scripts:** measure the fleet's Cargo settings on real repositories ([#79](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/79)) ([db352e9](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/db352e99cc01ad079dfab4c09d6e9984c038c46e))
* **skills:** rust-build-hygiene and rust-memory-efficient for workers and reviews ([#78](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/78)) ([4d35017](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/4d350175483eedb458c6be71f3e4004803389682))
* **skills:** short output, cargo fix, dependency rule and rust-analyzer build folder in rust-build-hygiene ([#85](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/85)) ([3ba5588](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/3ba5588a30955a62fd2fd2a4d64ec832adbb105d))
* **workers:** bound Cargo jobs and debug info in every worker session ([#75](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/75)) ([6b0db00](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/6b0db00b97ea941e1523039e0fa0fba8296584b6))


### Bug Fixes

* **bundles:** let worker sandboxes read mise's npm package store ([#47](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/47)) ([54b65ca](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/54b65cafbaa114ca19b9de83d4da1c6958a493bc))
* **bundles:** let worker sandboxes start the clients mise installs from npm ([#45](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/45)) ([5a2131d](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/5a2131d006430d2c8c2f3f4000113e550a7e7ac6))
* **host-config:** let NixOS worker sandboxes start nix-ld programs ([#48](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/48)) ([638b312](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/638b3129de8cb9dfb9da23eaf34066710a2927a5))
* **host-config:** let worker sandboxes read uv's Pythons ([#44](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/44)) ([03b9981](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/03b9981e701dad6f89f8f1cf8defe601cc0ca996))
* **hosts:** find the host id with the policy by path, and show why when it is missing ([#28](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/28)) ([ccbba62](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/ccbba624a5c25c72a22a1ea72eb5f5ebe0c2d1ec))
* **hosts:** give sandboxes on NixOS the CA bundle by its store path ([#90](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/90)) ([319f4f2](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/319f4f2c352838d59c564501a8e3581c511437b3))
* **hosts:** give the worker tmux, which every native harness needs ([#34](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/34)) ([31460da](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/31460da7d458e38eecd2dcefd14ca9bd765ebc0f))
* **hosts:** give Vibe workers their Omnigent tools by patching the installed omnigent ([#56](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/56)) ([d0f8bf3](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/d0f8bf36492f73e2dca09ab65115664dbc6a7bac))
* **hosts:** install precompiled toolchains on NixOS through nix-ld ([#37](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/37)) ([ee28ffd](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/ee28ffd696bf3fca77f1606ee521796553b47e25))
* **hosts:** keep a working Omnigent sign-in instead of signing in again ([#18](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/18)) ([91b7132](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/91b71321a3e90199138a599f4410da3aee3df21c))
* **hosts:** keep builds in a cgroup of their own so they never stall the host ([#61](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/61)) ([fe78459](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/fe78459abcd3346a38dc96b395264b006ba404f9))
* **hosts:** keep the host's identity when rewriting its config ([#39](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/39)) ([32654ad](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/32654addbb1a4552399ac4d88bb1f0b43f9c3bde))
* **hosts:** keep the worker's default Omnigent server in its config ([#40](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/40)) ([8462ca6](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/8462ca6a43e3ffaef6dc3f4362bd59abe79a4a92))
* **hosts:** let a sandboxed shell start on NixOS ([#59](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/59)) ([ad846d3](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/ad846d30d60c10d0324dc5dd0a39ad9da3a385a3))
* **hosts:** let every account read the builds cgroup ([#74](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/74)) ([53a433b](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/53a433b05e7dbcada9bedec4bf76f8a08d65e41a))
* **hosts:** npm installs authenticate to the package proxy, and omnigent runs on Python 3.13 ([#27](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/27)) ([e0127bd](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/e0127bd756d46fe5356d4c97e3f3545012a5ac7d))
* **hosts:** pass the worker environment through Omnigent's session allowlist ([#19](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/19)) ([12c23eb](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/12c23ebb97aa2e91a497cb376dc8a9dab41b92b7))
* **hosts:** put each pinned toolchain's bin directory on the workers' PATH instead of mise shims ([#16](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/16)) ([be54d13](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/be54d13df379597d6d63a7a81f161eb137df55e4))
* **hosts:** quote PATH in worker.env, which holds a space on macOS ([#91](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/91)) ([9ace9f1](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/9ace9f198e7b3f6a709f507e3479879d1633b800))
* **hosts:** resolve nix-ld to its store paths at every host start ([#49](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/49)) ([1b3364c](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/1b3364cc357cba423e143e34aa7865b40849e891))
* **hosts:** resolve PATH's system entries to store paths at every host start ([#54](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/54)) ([3e460d3](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/3e460d3b82d8deb91839aa58787b5584d3e0f41d))
* **hosts:** run Claude Code's install script, which mise's npm installer skips ([#35](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/35)) ([885ac1c](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/885ac1c460fe1c9f585f78c8d0b8194dfc7095cc))
* **hosts:** run the worker's commands from / instead of the owner's folder ([#21](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/21)) ([b4a5485](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/b4a5485579a6c0ca902c0d136a546ab359e8b091))
* **hosts:** show why the worker's installs fail, and fix the migration's first run ([#26](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/26)) ([fa0eed4](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/fa0eed47a3ad76879f07ae3f85bae42ca24723cb))
* **hosts:** the worker has one Claude in ~/.claude and one Codex ([#24](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/24)) ([f4c5ef1](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/f4c5ef1a2bc3b0cbb3dad4d1651df321778c5b21))
* **migrate:** clean the OpenCode copy without locking it ([#36](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/36)) ([5527cab](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/5527cab239341b46452c5096d068b313eff93e85))
* **migrate:** copy nested clones, survive a deleted submodule, and resume an interrupted copy ([#31](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/31)) ([bb88160](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/bb88160daac014f37993d70d416a9cefaa4e107f))
* **migrate:** copy submodules, and re-add worktrees of submodules ([#32](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/32)) ([98c92b1](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/98c92b15e78cc9e695e7eaab5a6b098393691d53))
* **migrate:** decide per agent home by its signed-in account, and move Codex too ([#23](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/23)) ([6d440d7](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/6d440d7b58d65f1d451d08c66deca4b87418525f))
* **migrate:** empty only the OpenCode sign-in tables the copy has ([#38](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/38)) ([486c8eb](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/486c8ebae4a416e70c3bd72308f0fff2b552a933))
* **migrate:** take rsync and sqlite3 from nixpkgs where a NixOS host lacks them ([#29](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/29)) ([9751baa](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/9751baaf1c2ef94ebdaa2b74f1283fbd92d79f10))
* **render:** workers run with open network, as Pi, OpenCode and ACP require ([#43](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/43)) ([76e9e37](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/76e9e37cf36807c26183bf2999e00644eaba141d))
* **setup:** find this host on the server by the id its service saved, not by hostname ([#58](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/58)) ([a259ab6](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/a259ab6a99622ef507a2d9d96d4b17190f33a985))
* **vibe:** give the Vibe launcher its key in a directory only Vibe's sandbox reads ([#46](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/46)) ([55c390e](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/55c390ea914d7f84df099f680361bb4f6ea142e2))
* **workers:** a worker sees its repository's .git and CI files ([#81](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/81)) ([85de6db](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/85de6db89a1f95e2ff09968e826ab79a76657c3d))
* **workers:** keep nix-ld's variables in worker sandboxes, and in Vibe's tool relay ([#57](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/57)) ([a217a77](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/a217a77f4d942eab90ef2c9f625d76fdd91aa437))
* **workers:** let Vibe and OpenCode workers run their tools without asking ([#51](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/51)) ([6c4ef3b](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/6c4ef3bbf86f052cfe0a03d779deda978bdef807))

## [0.1.2](https://github.com/JorisJonkers-dev/omnigent-fleet/compare/v0.1.1...v0.1.2) (2026-12-04)


### Bug Fixes

* **deploy:** sign in to auth-api with client_secret_post ([#10](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/10)) ([3537a85](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/3537a857fadd75af8639b9633dc1b951bb286b9f))

## [0.1.1](https://github.com/JorisJonkers-dev/omnigent-fleet/compare/v0.1.0...v0.1.1) (2026-12-04)


### Bug Fixes

* **deploy:** leave PORT to the runtime profile ([#7](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/7)) ([bee98ee](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/bee98ee5c3ecc694f880d5c4fce0dad236e5df4a))

## 0.1.0 (2026-12-04)


### Features

* choose each worker's model per dispatch from live catalogs ([#3](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/3)) ([de5fac8](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/de5fac8ace84f474fdcaac8745c321e2804377bb))
* **hosts:** check and store a worker account's secrets ([#5](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/5)) ([f5159a8](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/f5159a8d06c42ce9ef73b21f51530289035117a4))
* **hosts:** workers run as the owner's account, and one script enrols a host ([#6](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/6)) ([b14abf2](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/b14abf2753a5b8b90b6ce71303bbdef34a85f0ba))
* Omnigent server and worker fleet, first version ([#2](https://github.com/JorisJonkers-dev/omnigent-fleet/issues/2)) ([cf60ed9](https://github.com/JorisJonkers-dev/omnigent-fleet/commit/cf60ed970eb85e684f8a4cff6191c0df3cab7d61))

## Changelog
