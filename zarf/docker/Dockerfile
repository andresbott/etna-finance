# The container image of Etna. It compiles nothing: GoReleaser (dockers_v2 in .goreleaser.yaml) and `make docker-build` put
# the static binary at $TARGETPLATFORM/etna-finance in the build context.

# This stage runs on the platform of the build machine, and the image takes only files from it that are the same on every
# platform. So the arm64 image needs no emulation (QEMU) on an amd64 machine: keep RUN out of the last stage.
FROM --platform=$BUILDPLATFORM alpine:3.25 AS files
# ca-certificates for the HTTPS requests to the market data sources, tzdata for the TZ variable
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 1000 etna-finance \
    && adduser -S -D -H -u 1000 -G etna-finance -h /var/lib/etna-finance etna-finance \
    && mkdir -p /var/lib/etna-finance

FROM alpine:3.25
COPY --from=files /etc/passwd /etc/group /etc/
COPY --from=files /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=files /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=files --chown=1000:1000 /var/lib/etna-finance /var/lib/etna-finance

ARG TARGETPLATFORM
COPY $TARGETPLATFORM/etna-finance /usr/bin/etna-finance
COPY zarf/docker/config.yaml /etc/etna-finance/config.yaml

# Numeric, because Kubernetes cannot check runAsNonRoot against a user name.
USER 1000:1000
WORKDIR /var/lib/etna-finance
VOLUME /var/lib/etna-finance
EXPOSE 8085

ENTRYPOINT ["/usr/bin/etna-finance"]
CMD ["start", "--config", "/etc/etna-finance/config.yaml"]
