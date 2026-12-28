# Kompressor

App de escritorio para Windows que recodifica tu videoteca de H.264 a H.265
**midiendo antes lo que va a ganar en cada fichero**, y sin borrar nada sin tu
visto bueno.

Le das una carpeta —peliculas, documentales o series, con sus subcarpetas—, la
mira entera y te dice cuanto puede ahorrar en cada cosa. Tu ordenas por el que
mas promete y marcas los que quieras. El original no se toca hasta que apruebas
el resultado, y ni entonces se borra: va a una papelera.

```bash
pip install -r requisitos.txt
python app.py
```

La primera vez te pregunta donde tienes el video. No hay que editar ningun
fichero de configuracion a mano.

## Por que esta app no descarga torrents

Lo primero que uno piensa es: en vez de recodificar durante horas, bajate la
version en x265 que ya existe. Se midio sobre **195 peliculas** emparejadas por
IMDb ID contra el catalogo de YTS, y no funciona:

| | |
|---|---|
| Peliculas sondeadas | 150 (+45 de 2016 en adelante) |
| Con x265 a 1080p o menos en YTS | **0 de 139 halladas** |
| Con x265, pero solo en 2160p | 31 → mas grandes, no mas pequeñas |
| En estrenos de 2016+ con x265 de 1080p | 12 de 45, y solo 6 con fuentes y mas pequeñas |
| Ahorro medio de esas | 0,21 GB |
| **Total realista para toda la coleccion** | **~9 GB** |

YTS publica su catalogo en x264 para 720p y 1080p; solo hace x265 en 2160p. Donde
si hay x265 de 1080p, pesa apenas un 10 % menos que su propio x264, porque los
releases gastan la ventaja de H.265 en **mas calidad, no en menos bytes**.

Ademas te llevas el audio y los subtitulos de otro, que casi nunca son los que
tenias. Y el 87 % de aquella coleccion era anterior a 2016, donde el acierto
medido fue del **0 %**.

Recodificando en local se mide de verdad lo que cada fichero puede dar, y el
audio se copia intacto. Por eso la app hace eso y nada mas: **no busca, no
descarga y no habla con ningun sitio** salvo con tu Plex, si se lo pides.

## La idea central: sondear antes de codificar

El benchmark sobre esta misma biblioteca dio esto:

| Pelicula | bpp | CRF 22 | Resultado |
|---|---|---|---|
| Ikiru (960x720, 6,1 Mbps) | 0,371 | 1,45 Mbps | **−76 %** |
| Tres amores extraños (1488x1080, 12,7 Mbps) | 0,331 | 9,52 Mbps | −25 %, y a CRF 20 **crecia un 5 %** |

Dos ficheros con bits-por-pixel casi identico, resultados opuestos. La diferencia
es el grano de pelicula, que es carisimo de codificar. **El ahorro no se puede
predecir desde los metadatos.**

Por eso cada pelicula se sondea: se cortan 3 muestras de 30 s, se codifican y se
extrapola. Cuesta **90 segundos, 1/40 de la codificacion completa**, y decide con
dos criterios que tienen que cumplirse los dos:

- ahorro proyectado ≥ **25 %** — si no, sube el CRF
- **VMAF ≥ 92** — si no, lo baja

Si ningun CRF cumple ambos, la pelicula se marca **no rentable y no se codifica**.
En la prueba real, *Tres amores extraños* se descarto en 4 minutos en vez de
perder 40 codificandola para nada.

Encontrado el primero que cumple, la sonda **sigue apretando** de uno en uno
mientras las dos condiciones aguanten, y se queda con el ultimo que paso. Aceptar
el primero dejaba ahorro sin recoger: si arranca en 21 y pasa, nadie comprobaba
que el 23 tambien pasaria con un 15 % mas.

El VMAF solo se calcula cuando el tamaño ya convence: es el paso caro y no tiene
sentido medir la calidad de algo que vamos a descartar por gordo.

### Donde poner el suelo de calidad

Curva medida sobre tres peliculas reales de la biblioteca, mismo tamaño de
muestra, para que el umbral se elija con datos:

| CRF | Ikiru (planos estaticos) | Irreversible (digital oscuro) | 400 golpes (con grano) |
|---|---|---|---|
| 18 | 26 % · 97,3 | 63 % · 95,0 | **−18 %** · 95,3 |
| 20 | 49 % · 96,1 | 71 % · 93,8 | 16 % · 93,6 |
| 22 | 66 % · 94,6 | 77 % · 92,3 | 44 % · 91,5 |
| 24 | 76 % · 92,9 | 81 % · 90,5 | 65 % · 89,0 |
| 26 | 82 % · 90,9 | 83 % · 88,3 | 79 % · 86,3 |

*(ahorro · VMAF)*

Mismo bitrate de partida en las tres (~6 Mbps) y comportamientos opuestos. Con el
suelo en **94** se caen todas las peliculas con grano; en **92** entran casi todas
con ahorros del 45-75 %; en **90** entra todo pero ya se nota en un A/B.

Por defecto esta en **92**, porque el ultimo filtro no es el numero: eres tu con
el boton de comparar.

## Las dos pantallas

### 1 · Candidatas

Todo el catalogo, **ordenado por ahorro estimado, no por titulo**. Es lo que
convierte una tarea de 99 dias en una de cinco noches: puedes parar cuando el
premio deje de compensar el trabajo.

- Filtros por texto, codec, umbral de ahorro y umbral de **bpp** (bits por pixel
  y fotograma: por encima de 0,12 es grasa casi segura), y un desplegable
  **Mostrar** para ver tambien lo que ya esta en la cola, o solo lo descartado.
- **La obra entera desde la ficha**: al señalar un episodio, la ficha dice cuantos
  son, cuantos faltan por marcar, cuanto ahorran y cuanto tardan, y trae el boton
  «Marcar los N episodios». Tambien en el boton derecho.
- Panel de detalle con tres fotogramas del propio fichero y su ficha tecnica.
- **El pie es el centro de mando**: cuantas llevas marcadas, cuanto ocupan, cuanto
  se estima ahorrar y **cuantas horas de CPU** son (en noches de ocho horas). Ves
  el coste antes de comprometerte, no en la confirmacion.
- **«Marcar una tanda...»**: hasta llenar N horas de CPU, las N que mas ahorran,
  hasta liberar N GB, o todas las filtradas, con vista previa de cuantas son,
  cuanto tardan y cuanto ahorran. Responde a la pregunta real —«¿que cabe esta
  noche?»— en vez de a «marcar lo visible».

La estimacion de esta pantalla es deliberadamente conservadora (lleva el video al
bpp de los H.265 que ya tienes). La verdad la dice la sonda.

**La lista es siempre lo que queda por hacer.** Una pelicula ya sustituida
desaparece y no vuelve; las que estan en la cola o esperando visto bueno se
ocultan tambien, para no encolarlas dos veces, y el desplegable *«Mostrar:
tambien las que estan en la cola»* las trae de vuelta en gris con su estado al
lado del titulo. Si buscas una y no sale, el propio buscador avisa: «2
coincidencias mas estan en la cola».

Hace falta cruzar el catalogo con el journal para saberlo: **el catalogo viene de
Plex, que no se entera de una sustitucion hasta su siguiente escaneo**, asi que
por si solo seguiria ofreciendo como H.264 una pelicula que ya es H.265. El cruce
se rehace al volver a esta pestaña, que es cuando importa.

Las que quedaron en *no rentable*, *rechazada* o *dio error* si siguen a la
vista, etiquetadas y marcables: si bajas el suelo de calidad vuelven a ser
candidatas.

### 2 · Cola y visto bueno

```
pendiente → sondando → codificando → verificando → subtitulos → TU VISTO BUENO → sustituida
                │                        │
                ▼                        ▼
           no rentable                 error
```

**De `revision` no se sale solo.** La app codifica, verifica y prepara el
subtitulo, pero la sustitucion no ocurre hasta que la apruebas.

Dos botones para decidir en segundos en vez de en minutos:

- **Abrir en un dialogo, con el subtitulo** — salta a una frase larga sacada del
  propio `.srt`, no al principio de la pelicula.
- **Comparar original y nuevo, mismo instante** — abre las dos versiones a la vez.
  Es la pregunta que de verdad importa: *¿se ve peor?*

### Filtros de estado

Encima de la tabla hay una fila de filtros con su cuenta: **Todas · Te esperan ·
Trabajando · En espera · Fallidas · Descartadas · Rechazadas · Hechas**. Es la
pregunta que uno se hace al volver por la noche —«¿que me espera?», «¿que
fallo?»— convertida en un clic. Un filtro solo existe si su cuenta no es cero, y
al entrar en la pestaña con algo por aprobar ya esta puesto «Te esperan».

Al lado del filtro va la accion que se aplica a ese conjunto: «Sustituir las 3
revisadas» en *Te esperan*, «Reintentar las 4» en *Fallidas*, «Volver a
sondear...» en *Descartadas*, «Quitar las 9 en espera...» en *En espera* y
«Archivar las N resueltas» en *Todas*. La barra de arriba se queda solo con la
maquina —arrancar, parar al acabar, cortar— y el marcador.

**«Todas» es la lista de trabajo y no enseña lo archivado; cada filtro de estado
es el registro completo de su estado.** Archivar saca de «Todas» lo ya resuelto
—sustituido, rechazado o descartado— sin borrar nada: sigue contando en el
marcador y sigue saliendo en su filtro.

La ficha de la derecha actua en todos los estados, no solo en revision: una
fallida trae el motivo y «Reintentar esta»; una descartada, el motivo, el
veredicto («los otros 12 episodios convergen en CRF 22: parece un descarte de
medida») y «Volver a sondear esta»; con varias seleccionadas, cuenta cuantas y
ofrece lo que aplique a esa mezcla. Lo de una vez al mes —vaciar la cola,
archivar, la papelera— vive en el menu **Cola** de la barra de menus.

### Aprobar en lote

El boton **«Sustituir las N revisadas»**, junto al filtro *Te esperan*, manda al
NAS de una vez todo lo que espera visto bueno, en lugar de ir una por una. Lleva el numero y
el ahorro acumulado en la propia etiqueta, asi que se ve de un vistazo lo que hay
en la recamara.

Sigue habiendo una confirmacion —con la lista, el total a copiar y un aviso si
alguna tiene el subtitulo en **rojo**— pero solo una. Dentro va pelicula a
pelicula, **empezando por la que mas espacio libera**, y un fallo no detiene a las
demas: se anota y se sigue. El boton *Parar* del dialogo respeta la copia en
curso; nunca corta un fichero a medias.

Si algo falla, importa de que tipo es:

| | |
|---|---|
| **Reintentable** (corte de red, copia incompleta) | se queda en `revision`: basta con volver a darle |
| **Irrecuperable** (perdio el codificado, el original ya no esta) | pasa a `error`, hace falta mirarlo |

Sin esa distincion, un parpadeo del SMB mandaba la pelicula a `error` y costaba
otros cuarenta minutos de CPU rehacerla.

## Lo que protege tus ficheros

**El audio se copia sin recodificar.** Las pistas en español del ramal ESP
sobreviven intactas, y como la linea temporal no se mueve, **los subtitulos siguen
sincronizados por construccion**. Esto lo resuelve la eleccion de recodificar en
vez de descargar: un release distinto no da ninguna de las dos garantias.

Antes de tocar la biblioteca se comprueba, y si algo falla el original no se toca:

1. el resultado es HEVC de verdad
2. duracion dentro del ±0,5 % (una diferencia real delata otro montaje o un truncado)
3. misma resolucion
4. **el audio, en tres pasos** — aqui es donde se perderia el castellano:
   a) el mismo numero de pistas;
   b) **el mismo codec y los mismos canales en cada una**, que al copiarse sin
      recodificar tienen que coincidir clavados —esta es la prueba dura—;
   c) y los idiomas, distinguiendo tres casos distintos (ver abajo)
5. subtitulos incrustados conservados
6. el nuevo pesa menos que el viejo
7. y se decodifican 20 s de verdad, para descartar un fichero corrupto

La septima mira dos cosas **en positivo** —que ffmpeg termina bien y que salen
los fotogramas esperados— y solo suspende ante señales explicitas de corrupcion.
Lo que no reconoce se anota como informacion, no como veredicto.

Esto no es laxitud, es lo contrario. La version anterior suspendia ante
*cualquier* linea de stderr, y muchas peliculas de esta filmoteca traen marcas de
tiempo irregulares —lo mismo que desalineaba el VMAF— que hacen protestar al
multiplexor sin que el fichero tenga nada malo:

```
Application provided invalid, non monotonically increasing dts to muxer
```

Eso tiraba a la basura codificaciones de 39 minutos que estaban perfectas. Con el
recuento de fotogramas sigue cazando lo que importa: un fichero truncado al 45 %
falla con *«solo salieron 0 fotogramas de los ~240 esperados»*.

### Los idiomas del audio, y por que no basta con compararlos

Un MP4 con la pista en `und` (*indeterminado*) sale como MKV **sin etiqueta de
idioma**, porque Matroska no escribe ese elemento cuando no hay nada que decir.
Son la misma informacion —ninguna—, pero compararlas como cadenas las hacia
distintas y suspendia la pelicula. Otra hora de CPU a la basura.

Ahora se distinguen tres situaciones que no son iguales:

| Que pasa | Veredicto |
|---|---|
| La etiqueta se degrada a indeterminada | **pasa** — con el codec y los canales ya comprobados, la pista esta intacta |
| Desaparece un idioma sin que nadie quede sin etiquetar | **suspende** — se ha perdido de verdad |
| Aparece un idioma que antes no estaba | **suspende** — es otra pelicula, u otra mezcla |

La proteccion real no es la etiqueta: es el punto 4b, codec y canales pista a
pista. Un audio recodificado a mono no pasa por ahi ni con la etiqueta correcta.

`prueba_verificacion.py` monta nueve casos —tres inofensivos y seis destructivos—
y exige que cada uno acabe como debe. Cada vez que se afloje algo que protege
ficheros, ese fichero es el que tiene que demostrar que sigue sirviendo.

### El marcador

Arriba a la derecha, en verde, **el espacio que llevas liberado desde el
principio**. Es la unica cifra de toda la app que mira hacia atras en vez de
hacia el trabajo pendiente, y por eso se gana el sitio: recuerda para que era
todo esto cuando llevas cuarenta noches de codificacion.

Distingue dos cosas que no son iguales, porque confundirlas seria mentir:

- **liberado** — sustituidas cuyo original ya se purgo. Ese espacio esta libre.
- **al vaciar la papelera** — sustituidas con el original todavia retenido. Ese
  espacio **no** esta libre: mientras la papelera no se vacie ocupas incluso mas
  que antes, porque estan las dos copias.

El raton por encima da el desglose: cuantas peliculas, de cuanto a cuanto, y la
que mas dio.

### Medir la calidad de verdad, no solo proyectarla

La sonda *proyecta* desde unas muestras. Despues de codificar, la app **mide el
fichero terminado** contra su original, en mas puntos y **corridos media rejilla
respecto a los de la sonda** —si midiera en los mismos sitios no seria una
comprobacion, seria repetir la misma pregunta—. Cuesta menos de un minuto sobre
una codificacion de cuarenta, y sale en la columna *VMAF real*.

No suspende por si sola: el fichero existe y tienes el boton de comparar. Pero si
no llega al suelo aparece en **rojo**, en la tabla y en la ficha.

Los dos ficheros se abren en **la misma orden de ffmpeg** y se recortan con
`trim` sobre marcas absolutas. Buscar por separado en cada uno no vale: tienen
estructuras de GOP distintas, `-ss` al mismo segundo arranca desfasado una
fraccion de fotograma —se veia en las duraciones, 30,07 s contra 30,03 s— y **un
solo fotograma de desfase hunde el VMAF de 95 a 40**.

#### Como se limpia una medida que no se deja alinear

Aun con todo lo anterior hay tramos que no cuadran: cuando el original trae
marcas duplicadas, al codificar ffmpeg descarta esos fotogramas y a partir de ahi
el resultado deja de corresponderse fotograma a fotograma en tiempo absoluto.

Dos filtros, y el segundo es el que de verdad limpia:

**1. Por el minimo.** Medido sobre esta biblioteca la separacion no es ambigua:

| | media | minimo |
|---|---|---|
| tramos alineados | 93-97 | **76-89** |
| tramos desalineados | 28-53 | **0,0-4,5** |

Un fotograma a VMAF 4 dentro de un tramo que promedia 47 no es una pelicula mal
codificada: es comparar imagenes que no se corresponden.

**2. Por el mejor tramo.** El primero deja pasar los casos a medias —un tramo con
media 67 y minimo 30 no lo caza ningun umbral limpio—. Lo que lo resuelve es una
propiedad del problema: **la desalineacion solo puede bajar la puntuacion, nunca
subirla**. Asi que dentro de una misma pelicula a CRF fijo, los tramos mas altos
son los fiables, y una caida de 15 puntos respecto al mejor no es una escena mas
dificil, es una comparacion que se ha ido de sitio.

Si la codificacion fuese mala de verdad lo seria de forma pareja: el mejor tramo
tambien puntuaria bajo y no se descartaria nada. El filtro no puede tapar un mal
resultado, solo rescatar uno bueno mal medido.

**Y si quedan pocas muestras, se dice.** Con la mitad o menos, la medida se marca
poco fiable en vez de dar un numero con mas respaldo del que aparenta.

> Estos dos filtros aparecieron midiendo 19 peliculas ya codificadas: seis
> parecian estar por debajo del suelo —una daba 72,18— y **las seis eran
> artefactos de medida**. Bien alineadas dan entre 92,7 y 95,9.

Para lo ya codificado antes de que esto existiera: `procesar.py --medir-calidad`.

### Cuando la forma de medir cambia

`sonda.VERSION_SONDA` marca **como** se midio, no con que umbrales. Cuando cambia
el metodo, los CRF elegidos con el anterior dejan de ser comparables, y sin una
marca se quedarian en la base para siempre sin que nadie se entere.

`procesar.py --resondear` caduca los que **todavia no han costado CPU**, para que
se rehagan. A los que ya estan codificados no los toca —seria tirar horas— y
propone medirlos, que responde la misma pregunta sin repetir el trabajo.

### Cuando algo falla

El boton **«Reintentar las N»** del filtro *Fallidas* devuelve a la cola **todo lo
que quedo en error**, cayera donde cayera; la ficha de cada una trae «Reintentar
esta» para ir una a una. Lo unico que cambia es cuanto trabajo hay que
rehacer, y eso lo decide solo:

| | |
|---|---|
| El fichero codificado sigue en el area de trabajo | **solo se reverifica**, en segundos: seria absurdo repetir horas de CPU por un fallo posterior a la codificacion |
| No queda fichero (fallo en la sonda, o se borro) | **se rehace entera**, incluido el CRF, que puede venir de una medida que ya sabemos mala |

Tambien esta en `procesar.py --reintentar`.

### Cuando un descarte fue por decimas

La sonda decide con 90 segundos de muestras, y a veces descarta por un margen
de decimas: un episodio suelto que se queda en no rentable mientras sus veinte
hermanos convergen en el mismo CRF es casi siempre un artefacto de medida, no
una pelicula distinta. `_por_que_no_rentable.py` lo dice fila a fila.

El filtro *Descartadas* las enseña todas, y su accion **«Volver a sondear...»**
abre una lista para marcar **cuales** se remiden. Antes iban todas de golpe, que sirve la primera vez que
se estrena un suelo de calidad nuevo y ninguna de las siguientes: rescatar un
episodio costaba resondear los otros ciento noventa y nueve, a unos minutos de
CPU cada uno.

La lista trae **tambien las descartadas que ya se archivaron**, que no salen en
«Todas». Son justo las viejas, que es lo que suele hacer falta revisar. Para varias seguidas —una serie entera medida la
misma noche— vale Mayus+clic y la barra espaciadora, como en candidatas.

Marcado y aceptado, se rehace la medida **entera desde cero**: no se conserva
el CRF ni el VMAF anteriores, porque es justo la medida lo que se esta poniendo
en duda. Para una sola, la ficha trae «Volver a sondear esta» y el veredicto de
`_por_que_no_rentable.py`; para varias seleccionadas, el boton derecho.

### El orden de la sustitucion

1. copiar el nuevo a la carpeta destino con nombre provisional
2. comprobar que la copia llego entera
3. mover el original a la papelera — **dentro del mismo volumen es un renombrado
   instantaneo**, no una copia de 4 GB
4. renombrar el provisional a su nombre definitivo

Si algo se cae entre el 3 y el 4, el original esta en la papelera y el journal
sabe donde. Nunca hay un instante con dos versiones jugables ni con ninguna.

### El nombre no cambia nunca, y eso es a proposito

**El fichero nuevo conserva la extension del viejo**, aunque por dentro lleve
otro contenedor. Un `.avi` acaba siendo un Matroska llamado `.avi`.

Suena mal, y lo es, pero la alternativa es peor. Antes el resultado salia siempre
como `.mkv`, asi que `Peli (1999).avi` pasaba a `Peli (1999).mkv`: **otra ruta**.
Para Plex una ruta nueva es una pelicula nueva, y ahi se van la caratula que
pusiste a mano y el titulo que cambiaste. Conservando el nombre, Plex ve el mismo
fichero de siempre y no reemparaja nada.

Lo que va dentro se decide por el original, no por el nombre:

| Original | Contenedor real | Se llama |
|---|---|---|
| `.mp4`, `.m4v`, `.mov` | MP4, con `hvc1` y el indice al principio | igual que antes |
| todo lo demas | lo que diga `codificacion.contenedor` (Matroska) | igual que antes |

Un MP4 se queda en MP4 porque admite HEVC de sobra, y asi ni siquiera miente. La
etiqueta `hvc1` —y no `hev1`— es la que reconocen los cacharros de Apple y la que
deja a Plex servir el fichero tal cual en vez de recodificarlo al vuelo.

A ffmpeg el contenedor se le pasa con `-f`, porque si no lo elegiria por la
extension y escribiria un AVI de verdad, que para HEVC no vale.

**El precio:** cualquier cosa que elija el reproductor por la extension en vez de
mirar dentro puede atragantarse con un Matroska llamado `.avi`. Plex, mpv, VLC y
ffprobe detectan por contenido y no se enteran; algun televisor o algun DLNA, ni
idea. Si te da guerra, un `.mkv` de verdad se recupera renombrando el fichero.

### La papelera

Los originales van a `Z:\_papelera_kompressor`, conservando su ruta relativa. Esta
**fuera de la carpeta que escanea Plex**, asi que no aparecen duplicados.

**El espacio no se recupera hasta que la vacies tu.** La app enseña siempre
cuanto hay retenido, deja restaurar cualquiera y solo borra de verdad tras una
confirmacion que lista lo que se va a perder.

Al restaurar, ojo: como el H.265 ocupa **la ruta exacta** del original, devolver
el viejo a su sitio obliga a borrar el nuevo. La app lo dice antes, con lo que
pesa, y no lo hace sin que se lo confirmes; pero es una decision de verdad,
porque el nuevo hay que codificarlo otra vez desde cero.

## Subtitulos

Son dos cosas distintas y conviene no mezclarlas: **las pistas que viajan dentro
del fichero** y **el `.srt` que se deja al lado para que lo revises tu**.

### Las pistas de dentro

Se llevan todas, sin recodificar, con sus idiomas, sus titulos, sus marcas de
*forzado* y los capitulos. La unica excepcion es un subtitulo que el contenedor de
salida no admita, y hay uno de todos los dias: `mov_text`, el subtitulo de texto
corriente dentro de un MP4, no cabe en Matroska. Copiarlo a ciegas tumbaba la
codificacion entera en el fotograma cero, y encima *despues* de la sonda —que va
en `solo_video` y por eso pasaba sin enterarse—, o sea tirando el rato largo de
medir para morir al empezar de verdad.

Asi que se decide pista por pista: se copia lo que el contenedor acepta y se
convierte a SRT solo lo que no. Un ASS en un MKV sigue siendo ASS, con sus
posiciones y sus estilos; un `mov_text` de un MP4 llega como SRT.

### El `.srt` de al lado

El orden de busqueda no es casual: **primero el subtitulo incrustado en el propio
fichero** (2.449 de tus H.264 lo traen). Es el unico garantizado en sincronia con
esa copia. Solo si falta se mira un `.srt` vecino.

La comprobacion de sincronia la hace `ffsubsync`, que alinea el subtitulo contra
el audio por deteccion de voz y devuelve el desfase:

| | |
|---|---|
| **verde** | desfase < 0,3 s: sincronizado, no lo mires |
| **ambar** | corregible: lo aplica y lo anota |
| **rojo** | sin alineacion fiable: requiere tus ojos |

Asi solo revisas a mano el puñado de rojos, en vez de la lista entera.

Los subtitulos en imagen (PGS, VobSub) no se pueden convertir sin OCR: se marcan
y se dejan estar.

## Sin interfaz, para tandas nocturnas

```bash
python procesar.py --listar
python procesar.py --encolar-bpp 0.12 --max 20
python procesar.py --correr --max 20
```

Deja los trabajos en `revision`: **nunca sustituye nada sin la app**.

## Cuidado si tu video esta en un NAS

Tu videoteca puede estar donde quieras, incluida una unidad de red: leer de ahi
va bien. Pero **la carpeta de trabajo y las bases de datos tienen que estar en un
disco de esta maquina**. Codificar sobre SMB manda cada fotograma por el cable, y
SQLite sobre una unidad de red no bloquea bien y termina corrompiendose.

La app lo comprueba en los ajustes, al arrancar y en `comprobar_entorno.py`, y
avisa antes de dejarte guardar. Por defecto usa una carpeta dentro de tu perfil.

## Instalacion

```bash
pip install -r requisitos.txt
```

Fuera de pip hacen falta:

- **ffmpeg y ffprobe con `libx265` y `libvmaf`.** La compilacion gpl de BtbN los
  trae. Si no estan en el PATH, dilo en los ajustes.
- **Un reproductor**, para mirar el resultado antes de aprobarlo. VLC vale, pero
  **mpv es bastante mejor**: situa el instante con precision y carga el `.srt`
  sin rechistar. Descargalo de <https://mpv.io/installation/> y dejalo en
  `ext\mpv.exe`; la app lo prefiere automaticamente.
- **ffsubsync** (opcional), para comprobar la sincronia de los subtitulos.

Comprueba que todo esta en su sitio con:

```bash
python comprobar_entorno.py
```

### Si te haces un acceso directo en el escritorio

Apuntalo a `ejecutar.bat` y, en Propiedades -> Cambiar icono, **NO elijas
`recursos\kompressor.ico` si el proyecto vive en una unidad de red.** Windows no
carga el icono de un acceso directo desde una ruta de red: ni con la letra
mapeada (`D:\...`) ni con la ruta UNC completa (`\\servidor\...`). El acceso
directo se queda con la pagina en blanco generica y no hay ningun error en
ninguna parte que lo explique.

Copia el icono a un sitio del disco local y apunta ahi:

```bat
copy recursos\kompressor.ico "%LOCALAPPDATA%\kompresor\kompressor.ico"
```

Comprobado midiendo: dos accesos directos identicos y recien creados, con el
MISMO fichero de icono, uno apuntando a la copia local y otro a la unidad de
red; el primero pinta y el segundo no.

Nada de esto afecta al icono de la ventana ni al de la barra de tareas, que los
carga la propia app desde el repo y le da igual donde este.

## Ajustes

Menu **Programa → Ajustes**. Cuatro cosas:

- **Las carpetas con video.** Las que quieras, con sus subcarpetas. No pueden
  estar una dentro de otra: se contarian dos veces.
- **Donde se codifica.** En un disco local. Te dice cuanto libre queda.
- **Calidad y ahorro.** El suelo VMAF, el ahorro minimo y el preset de x265, con
  la explicacion al lado. El preset es uno solo para la sonda y la codificacion:
  se mide con el mismo con el que luego se codifica.
- **Plex, opcional.** Solo sirve para ir mas rapido (ver abajo).

Todo eso se guarda en `ajustes.json`, dentro de tu carpeta de usuario. El
`config.json` del repo son los valores por defecto del programa y no lleva nada
tuyo. Los que mas se tocan (el suelo, el ahorro y el preset estan tambien en
**Ajustes → Calidad y ahorro**, que escribe los dos presets a la vez):

| Clave | Que hace |
|---|---|
| `sonda.ahorro_minimo` | 0.25 — por debajo de eso no compensa codificar |
| `sonda.vmaf_minimo` | 92.0 — el suelo de calidad. Bajarlo da mas ahorro y mas riesgo |
| `sonda.crf_inicial` / `crf_maximo` | por donde empieza y hasta donde aprieta |
| `codificacion.preset` y `sonda.preset` | `medium`, y **los dos iguales**: la sonda mide con el preset con el que luego se codifica. `slow` da mejor calidad y tarda 2,5 veces mas |
| `codificacion.pix_fmt` | `yuv420p10le`: 10 bits comprime mejor aunque la fuente sea de 8 |
| `codificacion.margen_disco_gb` | cuanto sitio exige antes de empezar a codificar |

## Plex, si lo tienes

Es opcional y solo acelera. Sin Plex, poner al dia el catalogo significa pasarle
ffprobe a cada fichero. Con Plex se le pide lo que ya sabe por HTTP, se comprueba
contra el disco fichero a fichero, y **solo se mide lo que no cuadra**.

En una videoteca real de **17.605 ficheros: 70 segundos**. Sin Plex, mas de una
hora.

Hacen falta dos datos, y los dos se piden en **Programa → Ajustes**.

**La direccion del servidor.** Si Plex corre en este mismo ordenador,
`http://localhost:32400`. Si corre en un NAS u otro equipo, su IP en tu red:
`http://192.168.1.100:32400`. El puerto `32400` es siempre el mismo.

**El token.** Es una clave que genera Plex para que otros programas puedan
consultar tu biblioteca. **No es tu contraseña de Plex.** Para encontrarlo:

1. Abre Plex en el navegador.
2. Ponte sobre cualquier pelicula o episodio.
3. Menu `···` → **Obtener informacion** (*Get Info*).
4. Pulsa **Ver XML** (*View XML*). Se abre una pestaña nueva.
5. Mira la direccion de esa pestaña: al final pone `X-Plex-Token=xxxxxxxx`.
   Copia lo que hay detras del `=`.

En la app hay un boton **«¿De donde saco esto?»** con estos mismos pasos, y otro
para **probar la conexion**: si responde, te dice cuantas bibliotecas ve y cuales
de tus carpetas reconoce. Las que no reconozca se miden con ffprobe, que funciona
igual pero tarda mas.

El token se guarda en claro en tus ajustes; si eso te incomoda, deja Plex sin
configurar y no pierdes ninguna funcion, solo velocidad.

Ojo: Plex se usa como **pista**, nunca como verdad. El disco tiene la ultima
palabra. Si Plex dice que un fichero mide 4 GB y el disco dice otra cosa, se mide
con ffprobe. Asi el catalogo no puede mentir sobre lo que ya se convirtio.

## Series y documentales por episodios

Los episodios se agrupan por **la carpeta en la que estan**, no descifrando
nombres. Una carpeta es una obra; una pelicula es una obra de un episodio. De la
carpeta salen tambien la temporada (`Temporada 3`, `S02`, `T1`) y del nombre la
numeracion (`S01E05`, `1x05`, `Ep 5`).

Eso da dos cosas:

- **Marcar la obra entera** de un clic, en vez de 238 veces.
- **Heredar el CRF entre episodios.** Lo caro de una serie es sondear doscientas
  veces lo mismo. El CRF que funciono en un episodio se prueba **el primero** en
  el siguiente: si cumple calidad y tamaño en ese fichero, se acepta y se ahorra
  la busqueda entera; si no, se sigue buscando como siempre. Medido: 3 rondas de
  muestras frente a 1, casi 3 veces mas rapido, y el episodio raro —el rodado en
  pelicula, con grano— se detecta solo y se corrige.

Nunca se hereda de un episodio descartado por no rentable, ni de uno sondeado con
una version anterior de la medida. Se prefiere el de un episodio ya aprobado,
que ademas paso la verificacion y tu ojo.

## Rendimiento medido en esta maquina

i9-13900KF, 24 nucleos, x265 preset `medium`:

Sostenido sobre una pelicula entera, no en el arranque en frio (que llega a
picar 370 fps y engaña):

| Resolucion | fps de codificacion |
|---|---|
| 960x720 | ~96 |
| 1488x1080 | ~50 |

Regla practica: **~70 fps por megapixel**. Una pelicula de 2 h a 1080p son unos
50 minutos.

Las tandas por umbral de bpp, con ese rendimiento y los ahorros medidos a VMAF 92:

| Umbral | Peliculas | Ocupan | Ahorro | Horas de CPU | GB/hora |
|---|---|---|---|---|---|
| bpp ≥ 0,20 | 67 | 0,22 TB | 0,09–0,15 TB | 24 h | 5,0 |
| **bpp ≥ 0,12** | **115** | **0,32 TB** | **0,13–0,22 TB** | **44 h** | **4,0** |
| bpp ≥ 0,08 | 176 | 0,46 TB | 0,18–0,31 TB | 89 h | 2,9 |
| bpp ≥ 0,06 | 845 | 1,68 TB | 0,68–1,16 TB | 695 h | 1,4 |

La de bpp ≥ 0,12 son **115 peliculas, 44 h de CPU** —seis noches de ocho horas—
para recuperar entre 130 y 220 GB. De ellas 24 estan en el ramal ESP.

Es una guia para planificar, no una promesa: quien manda es la sonda, pelicula a
pelicula.

## Estructura

```
kompressor/
├── app.py                 la app
├── procesar.py            ejecutor sin interfaz
├── ejecutar.bat           lanza la app con doble clic
├── comprobar_entorno.py   diagnostico del entorno
├── vigila_journal.py      vigila el journal y guarda la prueba de lo que le pase
├── vigilar.bat            lanza el vigilante en segundo plano
├── captura.py             renderiza las dos pantallas a PNG
├── _ultimo_error.py       vuelca del journal todo lo que se sabe de un trabajo
├── _por_que_no_rentable.py  por que un descarte fue como fue, y si parece justo
├── config.json            valores por defecto del programa
├── requisitos.txt
├── pruebas.py             lanza todas las suites de golpe   <- antes de tocar nada
├── prueba_ffmpeg.py       el interbloqueo de tuberias, y la cancelacion
├── prueba_robustez.py     atascos, presupuestos y peliculas imposibles
├── prueba_verificacion.py nueve casos: que deje pasar lo bueno y pare lo malo
├── prueba_sustitucion.py  el camino peligroso, con ficheros de usar y tirar
├── prueba_lote.py         lo mismo, pero en lote y con un fallo a proposito
├── prueba_obras.py        el agrupado por obra, sobre formas de carpeta reales
├── prueba_sonda.py        la sonda, y su desempate ante un fallo por los pelos
├── prueba_raices.py       un disco apagado no puede llevarse el catalogo por delante
├── prueba_migracion.py    una base de la version anterior tiene que poder abrirse
├── prueba_ui.py           construye la interfaz sin pantalla
├── prueba_ajustes.py      el primer arranque de una instalacion recien bajada
├── recursos/
│   ├── icono.svg          el icono, de 32 px en adelante
│   ├── icono-pequeno.svg  el mismo, rehecho a mano para 16 y 24
│   ├── generar_icono.py   rasteriza los dos SVG y escribe el .ico
│   └── kompressor.ico     los siete tamaños, que es lo que carga la app
├── nucleo/
│   ├── config.py          config.json del repo + ajustes.json del usuario
│   ├── catalogo.py        escaneo con ffprobe y por Plex, a SQLite local
│   ├── sonda.py           busqueda de CRF con VMAF        <- el corazon
│   ├── codificar.py       codificacion al area de trabajo
│   ├── verificar.py       las 7 comprobaciones
│   ├── diagnostico.py     si un descarte fue de la pelicula o solo de la medida
│   ├── subtitulos.py      extraccion y sincronia
│   ├── reemplazo.py       sustitucion y papelera
│   ├── reproductor.py     abrir en el instante justo
│   ├── cola.py            orquestador de la tuberia
│   ├── obras.py           agrupar episodios por carpeta
│   ├── ffmpeg.py          envoltorio de ffmpeg
│   └── bd.py              catalogo.sqlite + journal.sqlite
└── ui/
    ├── tema.py            colores, medidas y la hoja QSS   <- todo el aspecto
    ├── ventana.py         las dos pestañas y la barra de estado
    ├── pantalla_candidatas.py
    ├── pantalla_cola.py
    ├── ajustes.py         la pantalla de ajustes
    └── modelos.py         el modelo de la tabla y su filtro

%LOCALAPPDATA%\kompressor\       fuera del proyecto, en disco local a proposito
├── ajustes.json           tus carpetas, tu Plex, tus rutas a ffmpeg
├── datos\                 catalogo.sqlite, journal.sqlite y copias\
└── trabajo\               area de staging (se puede borrar entera)
```

### Si vienes de una version anterior

El programa se llamo **`kompresor`** (con una sola `s`) hasta el 5 de septiembre
de 2026, y antes de eso **`h264-h265`**. Nada de eso te obliga a mover nada:

- **Tus datos.** La carpeta `%LOCALAPPDATA%\kompresor\` se sigue usando mientras
  tenga un `journal.sqlite` dentro. Si quieres el nombre nuevo, cierra la app y
  renombrala a `kompressor`; el programa la encuentra sola. El journal es lo
  unico que no se reconstruye, asi que nunca se mueve solo.
- **Tu papelera.** Los originales retirados hasta ahora estan en
  `_papelera_kompresor` y el journal guarda su ruta completa, asi que restaurar
  y vaciar siguen funcionando. Los nuevos van a `_papelera_kompressor`. Los tres
  nombres —incluido el `_papelera_h265` de la primera epoca— se ignoran siempre
  al escanear, para que un original retirado no vuelva a salir como candidato.

`catalogo.sqlite` es cache reconstruible: se puede borrar. **`journal.sqlite` no**:
es el unico rastro de que un original existio y de donde esta en la papelera.

## El aspecto: todo sale de `ui/tema.py`

Ningun color se elige a ojo. Antes cada pantalla se inventaba sus grises y habia
cinco distintos para «texto secundario»; ahora hay un sitio, y si un dia hay que
subir un contraste se toca ahi. Cuatro reglas gobiernan la interfaz:

- **Un color, un significado.** Verde = aprobar y ganancia, ambar = te toca a ti,
  rojo = peligro, azul = avanzar y foco. El unico verde relleno de toda la app es
  el boton de aprobar: si ves ese verde, es que algo se va a dar por bueno.
- **Jerarquia por peso.** Un solo boton relleno por pantalla. Lo destructivo lleva
  borde rojo, lo administrativo es plano. Y lo que ahora mismo no puede hacer nada
  —«Cortar ya» con la cola parada, el pie de la papelera vacia— **desaparece** en
  vez de quedarse gris ocupando sitio.
- **Las cifras mandan.** Columnas numericas en Consolas y alineadas a la derecha,
  porque en proporcional el `1` es mas estrecho que el `8` y comparar una columna
  de arriba abajo —que es literalmente el flujo— cuesta mas de lo que deberia.
  El verde del ahorro se calibro a 8:1 de contraste: antes daba 3,5:1, o sea que
  **el dato principal de la app era la columna mas dificil de leer**.
- **«TU VISTO BUENO» no se puede pasar por alto.** Fila teñida de ambar, contador
  en la barra de estado visible desde las dos pestañas, y al entrar en la cola se
  selecciona sola la primera que espera decision.

## Antes de congelarse, abandonar y seguir

Es el criterio de fiabilidad de la app, y no es negociable: **ninguna pelicula
puede dejar la cola clavada**. Vale mas perder una que perder la noche.

Tres capas:

**1. Vigilante de atascos.** Un hilo aparte mata el proceso si deja de dar
señales durante `tiempos.sin_avance` (5 min por defecto). Es la proteccion
importante, porque un ffmpeg atascado no da error ni excepcion ni nada: solo
silencio, y el bucle de lectura esperando para siempre.

**2. Presupuesto por pelicula.** Calculado sobre lo que *deberia* costar —los ~70
fotogramas por segundo y megapixel que mide esta maquina— y no sobre un numero
fijo: tres horas de 4K no se miden con la misma vara que un corto en blanco y
negro. Cubre el caso raro del proceso que sigue avanzando pero a paso de tortuga.

**3. Ninguna excepcion escapa de `procesar`.** Caiga donde caiga el desastre, la
pelicula se cierra en `error` con su motivo y la cola sigue con la siguiente.

**4. La copia al NAS se cronometra por trozos.** Es lo unico largo que no lanza
un proceso: si la red se degrada a la mitad, una copia de minutos se convierte en
un cuelgue sin sintomas. Ahora aborta y la pelicula se puede reintentar.

Todas las esperas son finitas y estan en `config.json`, seccion `tiempos`. No
queda ninguna llamada sin limite.

Lo que **no** se puede cubrir desde Python: un montaje SMB completamente muerto
bloquea dentro de la llamada al sistema y de ahi no rescata nadie. Se cubre lo
que si: el que va lentisimo pero responde.

```bash
python pruebas.py
```

Las trece suites en un par de minutos. Antes de tocar nada, y antes de publicar.

`prueba_robustez.py` lo demuestra con **un servidor que acepta la conexion y no
contesta jamas**. Una direccion inalcanzable no sirve: la red la rechaza en
segundos y eso la app ya lo maneja. El caso peligroso es el que no da ninguna
señal. Ademas pasa por la cola cinco peliculas imposibles —inexistente, vacia,
bytes al azar, truncada, y una carpeta en vez de un fichero— y exige que las
cinco acaben cerradas en decimas de segundo sin que nada escape.

## Dos trampas que costaron caro (por si vuelven)

**El VMAF hay que alinearlo o miente.** `libvmaf` empareja los fotogramas por
marca de tiempo, y buena parte de esta filmoteca las tiene irregulares: E.T.
llega a repetir la marca `0.125` dos veces, y su `avg_frame_rate` es
`2096052833/87422981` en vez de `24000/1001`. Cortar la referencia con `-c copy`
arrastra esas marcas rotas, y entonces se comparan fotogramas que no se
corresponden. El resultado era **44 donde la verdad era 96**.

El sintoma es inconfundible: **VMAF minimo de 0,00 con una media razonable**.

Reordenar los filtros no lo arregla — se probaron `fps` antes y despues de
`setpts`, y con `settb`, y las tres daban exactamente lo mismo. El problema no
esta en como se comparan, sino en unas marcas que ya vienen rotas.

La solucion es no heredarlas: **la referencia se decodifica y se rehace a
cadencia constante, sin perdida**. Cuesta medio segundo y ~180 MB por muestra
—nada, al lado de los 2-4 minutos que dura la sonda— y ademas se parece mas a lo
que hace la codificacion real, que tambien decodifica antes de codificar.

Efecto secundario que conviene saber: con la referencia limpia las puntuaciones
bajan **1-2 puntos** en las peliculas de marcas irregulares (y nada en las
limpias: Ikiru se movio 0,02). Antes los fotogramas duplicados se comparaban
consigo mismos y puntuaban ~100, inflando la media. La medida de ahora es mas
honesta, o sea que **el suelo de 92 es efectivamente mas exigente que antes**. Si
quieres el listón de antes, bajalo a 90.

`ffmpeg.vmaf()` **lanza excepcion** si ve un minimo en el suelo con una media
alta, en vez de devolver la medida falsa. Mejor gritar que mentir: fue esa guarda
la que destapo el caso de E.T.

**Las rutas de Windows no caben en un grafo de filtros.** `log_path=C\:/...` se
rompe con *"No option name near '/...'"*: los dos puntos tienen que sobrevivir a
dos niveles de parseo. La solucion no es escapar mas, es lanzar ffmpeg **dentro**
del directorio temporal y pasar un nombre pelado.

**stderr de ffmpeg va a un fichero, nunca a una tuberia.** `_lanzar_con_progreso`
solo lee stdout —de ahi saca el progreso—, asi que si stderr fuese una tuberia se
llenaria (~64 KB en Windows), ffmpeg se bloquearia escribiendo, no cerraria
stdout, y el bucle esperaria para siempre. **Interbloqueo clasico.**

Y no es teorico: `non monotonically increasing dts` se emite **a nivel de error,
una vez por fotograma afectado**, asi que cualquier pelicula con las marcas rotas
llena 64 KB en unos miles de fotogramas. *Our Blushing Brides* (1930) se quedo
colgada nueve horas y media justo al terminar de codificar.

`prueba_ffmpeg.py` lo reproduce: fuerza 400 KB por stderr —seis veces el bufer—,
comprueba primero que la avalancha es de verdad, y exige que aun asi termine, que
la cola del registro venga acotada, que no queden ficheros sueltos y que la
cancelacion siga obedeciendo.

## Cosas que quedan fuera a proposito

- **No renombra ficheros ni carpetas.** Muchos llevan el codec en el nombre
  (`... (h264) (2,06 G)`), asi que despues de sustituir mienten. Aun asi no se
  tocan: si tienes un organizador propio, no conviene que dos cosas peleen por lo
  mismo.
- **No descarga nada, ni busca nada fuera.** Solo habla con tu Plex, y solo si se
  lo pides.
- **No codifica en remoto.** Todo se hace en esta maquina; el video se lee de
  donde este, pero la CPU es la tuya.
