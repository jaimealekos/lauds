# descargas (orxata dentro de bibliotecario)

Cliente BitTorrent con web propia: es orxata copiado entero dentro de bibliotecario, para que bibliotecario no dependa de otro proyecto en marcha. Corre en el contenedor `bibliotecario-trabajador` del NAS nas (servicio `descargas`).

- **Origen:** repositorio orxata, commit `5c159e7` (2026-12-15), copiado el 2026-12-17. La documentación original está en `docs/` (arquitectura, API e interfaz).
- **Qué se cambió:**
  - Los valores por defecto de `orxata/config.py`, para el NAS: web en el 8096, BitTorrent en el 6882, estado en `/volume1/apps/bibliotecario/descargas/estado`, datos en `/volume1/media/.bibliotecario/descargas` y montaje vigilado `/volume1/media`. También las raíces navegables y las correspondencias con rutas de Windows.
  - El aviso de `orxata/cli.py`, que ahora remite a `docker compose` en lugar de systemd.
  - Las pruebas de esos valores por defecto.
  - Se ha quitado `tests/test_deploy.py`, que probaba el despliegue propio de orxata. Aquí el despliegue es el de bibliotecario (`deploy/trabajador/`).
- **Destino de «Procesar película»:** se configura en la web como destino local `/volume1/media/PELIS`, la biblioteca de películas de Plex.
- **Arranque:** `ORXATA_CONFIG=/volume1/apps/bibliotecario/descargas/config.toml python3 -m orxata`. Ejemplo de configuración: `config.example.toml`.
- **Pruebas:** `python3 -m pytest -q` y `node --test tests/js/*.mjs`. Necesitan los paquetes de Debian 13 `python3-libtorrent`, `python3-aiohttp`, `python3-numpy`, `python3-smbc`, `ffmpeg` y `python3-pytest*`.
