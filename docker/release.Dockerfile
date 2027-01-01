# Package the exact Linux executables verified against the GitHub release.
FROM debian:bookworm-slim
ARG TARGETARCH
ARG VERSION
ARG REVISION
LABEL org.opencontainers.image.title="Vauldy" \
      org.opencontainers.image.source="https://github.com/knoxmedia/Vauldy" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$REVISION"

RUN set -eu; \
    apt-get update; \
    case "$TARGETARCH" in \
      amd64) packages="libstdc++6 libnuma1 libx11-6 libxext6" ;; \
      arm64) packages="ffmpeg" ;; \
      *) exit 1 ;; \
    esac; \
    apt-get install -y --no-install-recommends ca-certificates $packages; \
    rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY ${TARGETARCH}/ ./
COPY config.yml ./
ENV KNOX_MEDIA_CONFIG=/app/config.yml \
    LD_LIBRARY_PATH=/app/tools/ffmpeg/bin \
    PATH=/app/tools/ffmpeg/bin:$PATH
RUN set -eu; \
    if [ "$TARGETARCH" = amd64 ]; then \
        sed -i 's|/usr/bin/ff|/app/tools/ffmpeg/bin/ff|g' config.yml; \
        ffmpeg -hide_banner -encoders | grep nvenc; \
    fi; \
    ffmpeg -version; \
    ffprobe -version
EXPOSE 8200
VOLUME ["/app/data"]
CMD ["/app/knox-media"]
