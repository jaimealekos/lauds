FROM debian:13-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        python3 \
        python3-libtorrent \
        python3-aiohttp \
        python3-numpy \
        python3-smbc \
        ffmpeg \
        ca-certificates \
        tzdata \
        python3-pytest \
        python3-pytest-asyncio \
        python3-pytest-aiohttp \
    && rm -rf /var/lib/apt/lists/*

# ffmpeg estático de BtbN (con libx265 y libvmaf), preparado por tools/construir.sh.
# El ffmpeg de Debian se queda para orxata.
COPY build/ffmpeg-btbn/ffmpeg build/ffmpeg-btbn/ffprobe /opt/ffmpeg/bin/
RUN chmod +x /opt/ffmpeg/bin/ffmpeg /opt/ffmpeg/bin/ffprobe

COPY modules/vespers/engine /app/descargas
COPY modules/scriptorium/engine /app/compresion
COPY modules/vigilia/engine /app/reproduccion

ENV TZ=Europe/Madrid PYTHONDONTWRITEBYTECODE=1
