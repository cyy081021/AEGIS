FROM scratch
COPY aegis-checksum /aegis-checksum
COPY isolation-probe /isolation-probe
USER 65532:65532
ENTRYPOINT ["/aegis-checksum"]
