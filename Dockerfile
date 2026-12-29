# syntax=docker/dockerfile:1.29
# The Omnigent server as the estate runs it: upstream's server image with the `kubernetes` extra,
# pinned by digest, run as an unprivileged user so deploy-kit's hardening posture admits it.
# Renovate bumps the tag and digest together; a bump is a `fix`, so it is released.
FROM ghcr.io/omnigent-ai/omnigent-server-kubernetes:v0.27.0@sha256:c95254514012d3bb17b4c74a00dc0257e6cffe39f016e0cc7f194f6c443820e7

# Upstream runs as root and writes only /data (the artifact volume) and /tmp. The volume is
# group-owned by the pod's fsGroup at mount; the directory here is for a run without a volume.
RUN groupadd --system --gid 10001 omnigent \
 && useradd --system --uid 10001 --gid 10001 --home-dir /tmp --shell /usr/sbin/nologin omnigent \
 && mkdir -p /data/artifacts /etc/omnigent \
 && chown -R 10001:10001 /data

# What the server lists beside its built-in harnesses. The folder is made above: one that COPY makes
# gets the file's mode, and the server cannot open it. It is read-only at run time, as the server
# only reads it; its state is in /data and the database.
COPY --chmod=0644 server/config.yaml /etc/omnigent/config.yaml
ENV OMNIGENT_CONFIG_HOME=/etc/omnigent

# By number, so the images lock records the uid and gid.
USER 10001:10001
