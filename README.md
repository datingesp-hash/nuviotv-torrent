# NuvioTV con motor de torrents

Compila [NuvioTV](https://github.com/youngchris29-art/NuvioTV) para Apple TV con un motor de torrents dentro de la app, sin servicio debrid ni servidor aparte.

- `engine/`: motor en Go ([anacrolix/torrent](https://github.com/anacrolix/torrent)). Sirve el vídeo en `127.0.0.1:11471`, con un máximo de 3 GB de caché en disco.
- `nuviotv-torrent.patch`: cambio sobre NuvioTV que convierte cada resultado torrent en un enlace a ese motor. También muestra títulos, carteles y logos en el idioma de metadatos elegido (TMDB), en vez de los que envía cada complemento.
- `.github/workflows/build.yml`: genera el IPA sin firmar.

Al reproducir un torrent, tu IP es visible para los demás participantes y también compartes datos. Úsalo solo con contenido que tengas derecho a descargar.

Proyecto personal, sin relación con Nuvio. Licencia GPL-3.0, como NuvioTV.
