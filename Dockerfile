# syntax=docker/dockerfile:1.29
# The Omnigent server as the estate runs it: upstream's server image with the `kubernetes` extra,
# pinned by digest, run as an unprivileged user so deploy-kit's hardening posture admits it.
# Renovate bumps the tag and digest together; a bump is a `fix`, so it is released.
FROM ghcr.io/omnigent-ai/omnigent-server-kubernetes:v0.26.0@sha256:fac790c507a98a5588f19e08e233356c7af05c3c639028dda48a66cfad8a147a

# Upstream runs as root and writes only /data (the artifact volume) and /tmp. The volume is
# group-owned by the pod's fsGroup at mount; the directory here is for a run without a volume.
RUN groupadd --system --gid 10001 omnigent \
 && useradd --system --uid 10001 --gid 10001 --home-dir /tmp --shell /usr/sbin/nologin omnigent \
 && mkdir -p /data/artifacts \
 && chown -R 10001:10001 /data

# By number, so the images lock records the uid and gid.
USER 10001:10001
