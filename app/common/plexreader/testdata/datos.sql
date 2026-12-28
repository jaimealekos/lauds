-- Biblioteca pequeña para las pruebas de plexreader.
-- Cubre los casos del criterio de aceptación con datos reales de Plex.

INSERT INTO schema_migrations (version) VALUES ('202203040100');
INSERT INTO schema_migrations (version) VALUES ('500000000001.231');

INSERT INTO library_sections (id, name, section_type, language, agent, scanner, uuid, created_at, updated_at) VALUES
  (1, 'Peliculas', 1, 'es-ES', 'tv.plex.agents.movie', 'Plex Movie', 'uuid-movies', 1670000000, 1670000000),
  (2, 'Series', 2, 'es-ES', 'tv.plex.agents.series', 'Plex TV Series', 'uuid-shows', 1670000000, 1670000000),
  (3, 'Musica', 8, 'es-ES', 'tv.plex.agents.music', 'Plex Music', 'uuid-music', 1670000000, 1670000000),
  (4, 'Videos', 1, 'es-ES', 'tv.plex.agents.none', 'Plex Video Files', 'uuid-videos', 1670000000, 1670000000);

INSERT INTO section_locations (id, library_section_id, root_path) VALUES
  (11, 1, '/pelis/segunda'),
  (10, 1, '/pelis/primera'),
  (12, 2, '/series'),
  (13, 3, '/musica'),
  (14, 4, '/videos');

INSERT INTO metadata_items
  (id, library_section_id, parent_id, metadata_type, guid, title, title_sort, original_title,
   edition_title, summary, tagline, content_rating, studio, year, originally_available_at,
   "index", absolute_index, duration, rating, audience_rating, rating_count, content_rating_age,
   added_at, updated_at, created_at, refreshed_at, deleted_at, slug, user_fields,
   user_thumb_url, user_art_url, user_banner_url, user_clear_logo_url, user_square_art_url,
   user_music_url, extra_data)
VALUES
  (1001, 1, NULL, 1, 'plex://movie/abc', 'Pelicula Principal', 'Pelicula Principal', 'Original',
   'Director''s Cut', 'Sinopsis', 'Lema', 'PG-13', 'Estudio A', 1998, 901238400,
   1, 2, 6000000, 7.5, 8.0, 100, 13,
   1651758240, 1753264640, 1670521093, 1753264640, NULL, 'pelicula-principal', 'lockedFields=1',
   'thumb', 'art', 'banner', 'logo', 'square',
   'theme', '{"at:ratingImage":"imdb://image.rating","url":"ignored","num":1,"obj":{"a":1}}');

INSERT INTO metadata_items
  (id, library_section_id, parent_id, metadata_type, guid, title, year,
   originally_available_at, added_at, updated_at)
VALUES
  (1002, 1, NULL, 1, 'com.plexapp.agents.imdb://tt9?lang=es', 'Pelicula Antigua', 1900,
   -2208988800, '2022-12-08 19:38:13', 'fecha-rota');

INSERT INTO metadata_items
  (id, library_section_id, parent_id, metadata_type, guid, title, extra_data)
VALUES
  (1003, 1, NULL, 1, 'com.plexapp.agents.imdb://ttA', 'Pelicula Sin Fecha', '{esto no es json');

INSERT INTO metadata_items
  (id, library_section_id, parent_id, metadata_type, guid, title)
VALUES
  (1004, 1, NULL, 1, 'plex://movie/shared', 'Pelicula Compartida'),
  (2001, 2, NULL, 2, 'plex://show/s1', 'Serie'),
  (3001, 3, NULL, 8, 'plex://artist/a1', 'Artista'),
  (4001, 4, NULL, 1, 'plex://movie/video1', 'Video Casero'),
  (4002, 4, NULL, 1, 'plex://movie/shared', 'Video Compartido'),
  (5001, NULL, NULL, 12, 'iva://extra/1', 'Trailer'),
  (9001, 1, NULL, 42, NULL, 'Background Processing List');

INSERT INTO metadata_items
  (id, library_section_id, parent_id, metadata_type, guid, title, "index")
VALUES
  (2002, 2, 2001, 3, 'plex://season/season1', 'Temporada 1', 1),
  (2003, 2, 2002, 4, 'plex://episode/ep1', 'Episodio 1', 1),
  (2004, 2, 9999, 4, 'plex://episode/huerfano', 'Episodio Huerfano', 2),
  (3002, 3, 3001, 9, 'plex://album/al1', 'Album', NULL),
  (3003, 3, 3002, 10, 'plex://track/t1', 'Pista', 1);

INSERT INTO metadata_items
  (id, library_section_id, parent_id, metadata_type, guid, title, title_sort, summary,
   added_at, user_thumb_url, extra_data)
VALUES
  (6001, 1, NULL, 18, 'plex://collection/c1', 'Coleccion Uno', 'Coleccion Uno', 'Resumen coleccion',
   1660000000, 'coll-thumb', '{"pv:foo":"bar","url":"ignored"}');

INSERT INTO metadata_items
  (id, library_section_id, parent_id, metadata_type, guid, title, added_at, extra_data)
VALUES
  (7001, NULL, NULL, 15, 'plex://playlist/p1', 'Lista Normal', 1660000100,
   '{"pv:owner":"1","pv:durationInSeconds":"1","url":"ignored"}'),
  (7002, NULL, NULL, 15, 'plex://playlist/p2', 'Lista Inteligente', 1660000200,
   '{"pv:owner":"2","url":"ignored"}');

INSERT INTO metadata_relations (id, metadata_item_id, related_metadata_item_id, relation_type)
VALUES
  (1, 1001, 5001, 5),
  (2, 1001, 5001, 1);

INSERT INTO tags (id, metadata_item_id, tag, tag_type, user_thumb_url) VALUES
  (1, NULL, 'Drama', 1, NULL),
  (2, NULL, 'Accion', 1, NULL),
  (3, NULL, 'Estudio A', 318, NULL),
  (4, NULL, 'Estudio B', 318, NULL),
  (5, NULL, 'Director Uno', 4, 'dir.jpg'),
  (6, NULL, 'Guionista Uno', 5, NULL),
  (7, NULL, 'Actor Uno', 6, 'actor.jpg'),
  (8, NULL, 'Productor Uno', 7, NULL),
  (9, NULL, 'Cap1', 9, NULL),
  (10, NULL, 'Cap2', 9, NULL),
  (11, NULL, 'intro', 12, NULL),
  (12, NULL, 'credits', 12, NULL),
  (13, NULL, 'imdb://tt1', 314, NULL),
  (14, NULL, 'tmdb://2', 314, NULL),
  (15, NULL, 'tvdb://3', 314, NULL),
  (16, NULL, 'mbid://x', 314, NULL),
  (17, NULL, 'imdb://tt99', 314, NULL),
  (18, NULL, 'Rara', 316, NULL),
  (19, NULL, 'Coleccion Uno', 2, NULL),
  (20, NULL, 'Pais Uno', 8, NULL),
  (21, NULL, 'HBO', 319, NULL),
  (22, NULL, 'Ignorado', 1, NULL),
  (23, NULL, 'Fantasma', 1, NULL),
  (24, NULL, 'imdb://ttB', 314, NULL);

INSERT INTO taggings
  (id, metadata_item_id, tag_id, "index", text, time_offset, end_time_offset)
VALUES
  (101, 1001, 1, 1, NULL, NULL, NULL),
  (102, 1001, 1, 2, NULL, NULL, NULL),
  (103, 1001, 2, 3, NULL, NULL, NULL),
  (104, 1001, 3, 4, NULL, NULL, NULL),
  (105, 1001, 4, 5, NULL, NULL, NULL),
  (106, 1001, 20, 6, NULL, NULL, NULL),
  (107, 1001, 21, 7, NULL, NULL, NULL),
  (110, 1001, 5, 10, 'Director', NULL, NULL),
  (111, 1001, 6, 11, 'Screenplay', NULL, NULL),
  (112, 1001, 7, 12, 'Personaje Principal', NULL, NULL),
  (113, 1001, 8, 13, 'Productor Ejecutivo', NULL, NULL),
  (114, 1001, 9, 14, 'Inicio', 0, 100000),
  (115, 1001, 10, 15, NULL, 100000, 200000),
  (116, 1001, 11, 16, 'intro', 0, 60000),
  (117, 1001, 12, 17, 'credits', 5000000, 6000000),
  (120, 1001, 13, 20, NULL, NULL, NULL),
  (121, 1001, 14, 21, NULL, NULL, NULL),
  (122, 1001, 15, 22, NULL, NULL, NULL),
  (123, 1001, 16, 23, NULL, NULL, NULL),
  (124, 1001, 17, 24, NULL, NULL, NULL),
  (125, 1001, 18, 25, 'Texto raro', NULL, NULL),
  (126, 1001, 19, 26, NULL, NULL, NULL),
  (127, 1003, 24, 1, NULL, NULL, NULL),
  (201, 2001, 19, 1, NULL, NULL, NULL),
  (601, 6001, 22, 1, NULL, NULL, NULL),
  (801, 8888, 23, 1, NULL, NULL, NULL);

INSERT INTO media_items
  (id, library_section_id, metadata_item_id, container, duration, bitrate, width, height,
   display_aspect_ratio, frames_per_second, video_codec, audio_codec, audio_channels, size,
   source, hints, settings, sample_aspect_ratio, color_trc, proxy_type, optimized_for_streaming,
   interlaced, media_analysis_version, deleted_at, extra_data)
VALUES
  (100, 1, 1001, 'mkv', 6000000, 8000, 1920, 1080,
   1.777, 23.976, 'h264', 'aac', 6, 1000000,
   'source-a', 'hint-a', 'settings-a', 1.0, 'bt709', 0, 1,
   0, 5, NULL, '{"ma:bitDepth":"10","provider":"x","url":"ignored"}');

INSERT INTO media_items
  (id, library_section_id, metadata_item_id, container, duration, bitrate, width, height,
   size, source)
VALUES
  (101, 1, 1001, 'mp4', 5900000, 5000, 1280, 720, 800000, 'source-b');

INSERT INTO media_parts
  (id, media_item_id, hash, open_subtitle_hash, file, "index", size, duration, extra_data)
VALUES
  (1001, 100, 'hash1', NULL, '/media/pelicula-parte1.mkv', 1, 600000, 3000000, '{"partkey":"pv"}'),
  (1002, 100, NULL, NULL, '/media/pelicula-parte2.mkv', 2, 400000, 3000000, NULL),
  (1003, 101, NULL, NULL, '/media/pelicula-alt.mp4', 1, 800000, 5900000, NULL);

INSERT INTO media_streams
  (id, stream_type_id, media_item_id, media_part_id, "index", codec, language, channels,
   bitrate, "default", forced, url, extra_data)
VALUES
  (2001, 1, 100, 1001, 0, 'h264', '', NULL, 4000, 1, 0, '',
   '{"ma:videoProfile":"main 10","url":"ignored"}'),
  (2002, 2, 100, 1001, 1, 'aac', 'spa', 6, 384, 0, 0, '', NULL),
  (2003, 3, 100, NULL, 2, 'srt', 'spa', NULL, NULL, 0, 1,
   'file:///volume1/media/PELIS/NONESP/2016/13%20Hours%20The%20Secret%20Soldiers.srt',
   '{"ma:format":"srt"}'),
  (2004, 3, 101, 1003, 0, 'srt', 'eng', NULL, NULL, 0, 0,
   'https://example.com/subs.srt', NULL),
  (2005, 9, 101, 1003, 1, 'xyz', NULL, NULL, NULL, 0, 0, '', NULL);

INSERT INTO accounts (id, name, created_at, updated_at) VALUES
  (0, NULL, 1670000000, 1670000000),
  (1, 'Ana', 1670000000, 1670000000),
  (2, 'Ana', 1670000000, 1670000000);

INSERT INTO devices (id, name, platform) VALUES
  (5, 'Samsung TV', 'smarttv'),
  (6, NULL, 'Android');

INSERT INTO metadata_item_settings
  (id, account_id, guid, rating, view_offset, view_count, last_viewed_at, skip_count)
VALUES
  (1, 1, 'plex://movie/shared', 7.5, 12345, 2, 1700000000, 1),
  (2, 1, 'plex://movie/abc', NULL, NULL, NULL, NULL, NULL),
  (3, 2, 'plex://movie/desconocido', 5.0, NULL, 1, NULL, 0),
  (4, 2, 'plex://movie/abc', 8.0, 0, 1, 1700000400, 0);

INSERT INTO metadata_item_views
  (id, account_id, guid, metadata_type, library_section_id, grandparent_title,
   parent_index, parent_title, "index", title, viewed_at, grandparent_guid, device_id, view_type)
VALUES
  (1, 1, 'plex://movie/abc', 1, 1, NULL,
   NULL, NULL, 1, 'Pelicula Principal', 1700000100, NULL, 5, 0),
  (2, 2, 'plex://movie/shared', 1, 4, NULL,
   NULL, NULL, 1, 'Video Compartido', 1700000050, NULL, 999, 0),
  (3, 1, 'plex://no/existe', 2, 2, NULL,
   NULL, NULL, NULL, 'Serie perdida', 1700000200, NULL, 6, 0);

INSERT INTO play_queue_generators
  (id, playlist_id, metadata_item_id, uri, "order", created_at, updated_at)
VALUES
  (1, 7001, 1001, NULL, 1, 1670000000, 1670000000),
  (2, 7001, 3003, NULL, 2, 1670000000, 1670000000),
  (3, 7002, NULL, 'library://x/directory/1', 0, 1670000000, 1670000000),
  (4, 7002, NULL, 'library://x/directory/2', 1, 1670000000, 1670000000);
