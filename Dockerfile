# Container image of the CLI, built by GoReleaser (dockers_v2) from the
# release binaries. No shell, runs as non-root. See README "Container".
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
ARG TARGETPLATFORM
COPY $TARGETPLATFORM/exitclock /usr/local/bin/exitclock
WORKDIR /out
ENTRYPOINT ["/usr/local/bin/exitclock"]
