/* Arrastrar una fila para cambiarla de sitio, como en Spotify.
 *
 * SE AGARRA DE LA FILA ENTERA, sin asa. Una asa sería inequívoca, pero mete un
 * elemento más en un renglón que ya tiene número, play, portada, estrellas y
 * menú, y obliga a apuntar a un blanco de doce píxeles. Lo que distingue un
 * clic de un arrastre es un UMBRAL: hasta que el puntero no se ha movido unos
 * píxeles no pasa nada, y por debajo de eso el clic sigue siendo un clic. Sin
 * el umbral, cualquier temblor al pulsar el play movería la canción.
 *
 * NO SE ARRASTRA DESDE LOS MANDOS de la fila —el play, las estrellas, el menú—
 * porque ahí el gesto ya significa otra cosa.
 *
 * CÓMO SE MUEVE, que es lo que lo hace parecer suave: la fila cogida se separa
 * con `translate` y sigue al puntero, y las que hay entre su sitio de origen y
 * el de destino se apartan un hueco, también con `translate`. Nadie toca el DOM
 * mientras dura: mover elementos de verdad en cada píxel obliga al navegador a
 * recalcular la lista entera y se nota. El DOM se reordena UNA vez, al soltar.
 *
 * SE ARRASTRA EL BLOQUE ENTERO, no solo la fila cogida. Si esa fila está entre
 * las seleccionadas —lo dice `filasDeBloque`, que trae quien monta esto—, viajan
 * juntas todas las seleccionadas, conservando su orden relativo y reuniéndose al
 * soltar aunque Ctrl+clic las dejara sueltas. Si la fila cogida no está
 * seleccionada, el bloque es ella sola y todo esto no cambia nada. El dónde cae
 * no es la fila de debajo sino un HUECO de inserción: por eso no se habla de
 * «hasta» sino de hueco. Con un bloque contiguo, soltar dentro del tramo que ya
 * ocupa no mueve nada; con las filas sueltas, el mismo hueco las reúne.
 *
 * Y al soltar no se repinta la lista: se cambia el elemento de sitio y se
 * renumeran las filas. Repintar mandaría el scroll arriba y perdería la fila
 * que se acaba de mover de vista, que es justo lo que uno quiere seguir
 * mirando.
 *
 * SE MONTA UNA VEZ Y SOBRE LA RAÍZ, no sobre cada lista. La primera versión se
 * enganchaba a la lista recién pintada, y no funcionaba: `pintar` escribe el
 * HTML DENTRO de `startViewTransition`, y ese callback es asíncrono, así que
 * enganchar «justo después de pintar» era enganchar a la vista ANTERIOR —o a
 * nada—. Peor todavía, no fallaba en todas partes: si la pestaña está oculta o
 * el sistema pide menos animación, `pintar` escribe al instante y entonces sí
 * funciona. Es decir, funcionaba en la máquina donde se probaba y no en la de
 * quien lo usa. Delegando desde un padre que no se repinta nunca, el problema
 * no existe.
 */

import { ajustesAhora } from './config.js';
import { reordenarBloque, comprobarMismosNodos } from './reordenar.js';

const UMBRAL = 5;          // píxeles antes de considerar que esto es un arrastre reordenando

/* Sacar una pista hacia la izquierda es un gesto menos frecuente que reordenar,
 * y uno que además convive con él sobre la misma fila: hace falta un umbral
 * más largo para que un temblor al pulsar, o el arranque de un reordenar
 * normal, no se cuele como esto. */
const UMBRAL_FUERA = 28;

/* Qué gesto arranca con este movimiento, o `null` si todavía no toca. Vive
 * aparte del `pointermove` para poder probarlo sin puntero ni DOM.
 *
 * DONDE SE PUEDE REORDENAR hay dos gestos sobre la misma fila y hay que
 * desempatarlos por la dirección: la izquierda dominante saca la pista hacia la
 * barra —con su umbral más largo—, y el vertical reordena. Sin ese desempate,
 * una diagonal hacia la izquierda se colaría como un reordenar a medio camino.
 *
 * DONDE NO SE PUEDE REORDENAR —búsqueda, álbum, artista, cola, tarjetas,
 * playlists inteligentes— el gesto de sacar no compite con nada, así que vale
 * en CUALQUIER dirección: antes se exigía la izquierda dominante, y una
 * diagonal empinada hacia abajo no armaba nunca nada. La distancia euclídea
 * conserva el umbral largo de siempre. */
export function gestoInicial(dx, dy, puedeReordenar) {
  if (!puedeReordenar) {
    return Math.hypot(dx, dy) >= UMBRAL_FUERA ? 'fuera' : null;
  }
  const izquierdaDomina = dx < 0 && -dx > Math.abs(dy);
  if (izquierdaDomina) return -dx >= UMBRAL_FUERA ? 'fuera' : null;
  return Math.abs(dy) >= UMBRAL ? 'reordenar' : null;
}

// El fantasma que sigue al puntero mientras se saca una pista. Ya está en el
// HTML (`public/index.html`), sin usar por nadie más; aquí se rellena y se
// mueve. Un solo elemento reciclado, no uno nuevo por arrastre.
const fantasma = document.getElementById('drag-ghost');

/* CON EL DEDO NO. En una pantalla táctil, arrastrar arriba y abajo ya significa
 * otra cosa: el scroll de la lista. Robárselo obligaría a inventar otra forma
 * de entrar en el gesto —una pulsación larga, un asa— y a pelearse con
 * `touch-action`. Reordenar es cosa del ratón, como quitar con SUPR.
 *
 * SE MIRA EL DEDO QUE TOCA, NO EL APARATO. La primera versión de esto
 * preguntaba `(pointer: coarse)`, y eso estaba mal: esa consulta describe el
 * puntero PRINCIPAL del aparato, no el que se está usando ahora. Un portátil
 * con pantalla táctil contesta que sí aunque estés con el ratón, y ahí el
 * arrastre desaparecía sin dejar rastro ni error. `pointerType` viene en el
 * evento y dice qué lo ha provocado de verdad. */

/* SEGUNDO GESTO EN EL MISMO FICHERO: arrastrar una pista hacia un lado y
 * soltarla sobre una playlist de la barra lateral, para añadirla al final. Esa
 * dirección es la IZQUIERDA solo donde también se puede reordenar; donde no,
 * el gesto no compite con nada y se arma en cualquier dirección (ver abajo).
 * Vive aquí, y no en un módulo aparte, porque los dos gestos arrancan del
 * MISMO `pointerdown` —una fila no sabe de antemano si el usuario va a
 * reordenar o a sacarla de la lista— y tienen que dejar de estorbarse sin que
 * nadie fuera de este fichero se entere.
 *
 * SE DISTINGUEN POR LA DIRECCIÓN, no por dónde se suelta, y SOLO DONDE SE
 * PUEDE REORDENAR: allí reordenar entra con el movimiento VERTICAL y sacar la
 * pista, con la IZQUIERDA. El horizontal manda sobre el vertical en ese
 * desempate: mientras el movimiento sea más horizontal que vertical, reordenar
 * se queda esperando aunque ya haya cruzado su umbral, y solo se arma si el
 * vertical pasa a dominar. Sin ese desempate, una diagonal hacia la izquierda
 * se colaría como medio reordenar antes de decidirse. Donde el reordenar ni se
 * plantea —búsqueda, álbum, artista, cola, tarjetas, playlists inteligentes—
 * no hay nada que desempatar: sacar la pista se arma en cualquier dirección,
 * que es lo que deja arrastrarla en diagonal.
 *
 * SOLO SE ARMA UNO, y para siempre dentro de ese `pointerdown`: en cuanto un
 * gesto entra de verdad —cruza su umbral, con la izquierda dominante si
 * compite con reordenar o en cualquier dirección si no— el otro queda
 * descartado. La decisión vive en las mismas variables (`arrastrando` /
 * `arrastrandoFuera`) que ya comparten `fila`, `cont` e `idPuntero`, así que no
 * hace falta ningún cerrojo aparte: basta con mirarlas antes de decidir nada.
 *
 * EL FANTASMA lleva `pointer-events: none` en su CSS a propósito: si
 * recibiera eventos, `elementFromPoint` vería el fantasma en vez de la fila de
 * la barra lateral que hay debajo, que es justo lo que hace falta saber para
 * señalar el destino y para decidir si soltar ahí vale.
 *
 * TERCER ORIGEN, MISMO GESTO «FUERA»: la tarjeta de un álbum también lo arma,
 * para soltarla en una colección de la barra —la marca `data-album` la pone
 * `tarjeta()` en views.js, cuando se le pasa la clave del álbum; la usan tanto
 * `tarjetaAlbum` como la ficha de una colección, que pinta las suyas con la
 * misma función—, pero SOLO ese: una tarjeta no vive en una lista ordenable,
 * así que desde ahí el reordenar ni se plantea. Al ser ella misma un
 * `<a href>`, lleva `draggable="false"` puesto en el HTML —si no, el arrastre
 * nativo del enlace se dispara solo, con su propio fantasma, y pisa al
 * nuestro—, y el clic que sigue al soltar se traga igual que el de una fila,
 * para que no navegue al álbum. */

/* `raiz` es un elemento que NO se repinta —el contenedor de la vista—;
 * `seArrastra(cont, fila)` dice si esa fila de esa lista se puede REORDENAR (el
 * gesto vertical); `filasDeBloque(cont, fila)`, si está, devuelve las filas que
 * viajan juntas —la selección entera cuando `fila` está en ella, o `[fila]`— y
 * por defecto el bloque es solo la fila cogida. `alSoltar(cont, bloque, hueco)`
 * se llama solo si de verdad cambió de sitio: `bloque` son los ÍNDICES (en el
 * orden de la lista, antes de mover) de las filas que se han movido y `hueco` es
 * el de inserción donde han caído; es quien habla con el servidor.
 *
 * `objetivoFuera(el, origen)` recibe el elemento que hay bajo el puntero
 * (`elementFromPoint`) y el elemento del que se tiró —una fila de pista o la
 * tarjeta de un álbum, para que quien decide sepa qué tipo de lista encaja
 * sin que este módulo tenga que saber nada de playlists ni colecciones— y
 * devuelve la fila de la barra lateral válida como destino, o `null` si ahí no
 * hay ninguna — toda la lógica de qué vale como destino (que el tipo de
 * origen encaje con el tipo de lista, que la barra esté enseñando esa clase,
 * que no sea inteligente, que no lleve ya lo que se suelta) vive en quien
 * llama, igual que pasa con `seArrastra`. `alSoltarFuera(origen, filaDestino)`
 * se llama solo si se suelta sobre un destino válido.
 *
 * `alArmarFuera(origen)` se llama UNA vez, al armar el gesto de sacar la pista
 * —hacia la izquierda donde se puede reordenar, en cualquier dirección donde
 * no—, y no en cada `pointermove`, para que quien llama pueda calcular de
 * una tacada qué filas de la barra ya no admiten esto (mirando su propia
 * caché y pidiendo en segundo plano las que falten), en vez de tener que
 * adivinarlo destino a destino según pasa el puntero por encima.
 * `alTerminarFuera()` es su cierre: se llama al final de este gesto pase lo
 * que pase -soltado en un destino válido, en el vacío, o cancelado con
 * Escape-, para que lo que se calculó en `alArmarFuera` se pueda olvidar sin
 * que una respuesta de red que llegue tarde reviva algo de un gesto que ya
 * terminó. */
export function montarArrastre(raiz, { seArrastra, filasDeBloque, alSoltar, objetivoFuera, alSoltarFuera, alArmarFuera, alTerminarFuera, rotuloFuera }) {
  let cont = null, fila = null, filas = [], bloque = [], bloqueIdx = [], hueco = 0;
  let x0 = 0, y0 = 0, alto = 0, arrastrando = false, idPuntero = null;
  let puedeReordenar = false, arrastrandoFuera = false, destinoFuera = null;

  raiz.addEventListener('pointerdown', (e) => {
    if (e.button !== 0 || e.pointerType === 'touch') return;
    const fPista = e.target.closest('.pista');
    // El otro origen posible: la tarjeta de un álbum (ver el tercer párrafo
    // de la cabecera del fichero).
    const f = fPista || e.target.closest('.tarjeta[data-album]');
    if (!f) return;
    // La tarjeta de una carpeta del Explorador con Edición activa la arrastra
    // edicion-explorador.js (mover carpetas): aquí se cede para que no haya
    // dos fantasmas sobre el mismo `#drag-ghost`.
    if (!fPista && f.dataset.carpeta !== undefined && ajustesAhora() && ajustesAhora().edicionActivo) return;
    /* En una fila de pista el gesto arranca desde CUALQUIER punto —número,
     * play, carátula, título, artista, álbum, hueco, duración o menú—, y los
     * clics que no llegan a cuajar siguen funcionando igual: solo se traga el
     * que sigue a un arrastre ya armado. Por eso lo único que descarta aquí es
     * la nota, que tiene su propio gesto de puntuar. En una tarjeta —que es
     * ELLA MISMA un <a>— sí se descartan sus mandos propios —el play—, pero no
     * la propia `f`. */
    if (fPista) {
      if (e.target.closest('.pista-nota')) return;
    } else {
      const mando = e.target.closest('button, a, .pista-nota');
      if (mando && mando !== f) return;
    }
    let c;
    if (fPista) {
      c = f.closest('.pistas');
      if (!c) return;
    } else {
      /* Una tarjeta no vive en una lista ordenable: no hay reordenar posible
       * y el único gesto que puede armarse es sacarla hacia la barra. Aun así
       * hace falta un contenedor real —la retícula que la aloja— para
       * tragarse el clic al soltar y anular la selección de texto mientras
       * dura el arrastre, lo mismo que hace `.pistas` con una fila. */
      c = f.closest('.rejilla') || f.parentElement || f;
    }
    /* Aquí solo se decide si el REORDENAR es posible —lo dice `seArrastra`,
     * pensado para eso, y solo tiene sentido con una fila—. Sacar la pista no
     * tiene ese filtro de entrada —hacia la izquierda donde se puede
     * reordenar, en cualquier dirección donde no—: vale en cualquier lista de
     * pistas y en cualquier tarjeta de álbum, y quien de verdad decide si el
     * sitio donde se suelta es válido es `objetivoFuera`, más abajo. */
    puedeReordenar = fPista ? seArrastra(c, f) : false;

    cont = c;
    fila = f;
    x0 = e.clientX;
    y0 = e.clientY;
    idPuntero = e.pointerId;
    arrastrando = false;
    arrastrandoFuera = false;
    destinoFuera = null;
  });

  raiz.addEventListener('pointermove', (e) => {
    if (!fila || e.pointerId !== idPuntero) return;
    /* SIN BOTÓN APRETADO NO HAY ARRASTRE. Mientras ningún gesto ha entrado
     * todavía, el `pointerdown` no ha capturado el puntero, así que si el ratón
     * se suelta FUERA de `raiz` —sobre la barra de abajo, en el hueco de debajo
     * de la lista, fuera de la ventana— no llega ningún `pointerup` aquí y el
     * apunte se queda armado con su `x0`/`y0` viejos. Al volver el ratón por
     * encima, un movimiento cualquiera arrancaba el gesto
     * SIN QUE NADIE ESTUVIERA PULSANDO NADA, con su fantasma y su captura de
     * puntero, y el siguiente clic soltaba la pista en una playlist. `buttons`
     * dice qué botones siguen apretados de verdad: a cero, esto se cancela. */
    if (!arrastrando && !arrastrandoFuera && e.buttons === 0) { olvidar(); return; }
    const dx = e.clientX - x0;
    const dy = e.clientY - y0;

    if (!arrastrando && !arrastrandoFuera) {
      /* La decisión está en `gestoInicial`: con reordenar posible, el
       * horizontal manda sobre el vertical y la izquierda dominante espera a
       * su umbral largo; sin reordenar posible, sacar la pista vale en
       * cualquier dirección. */
      const gesto = gestoInicial(dx, dy, puedeReordenar);
      if (gesto === null) return;
      if (gesto === 'fuera') { iniciarFuera(e); return; }
      arrastrando = true;
      filas = [...cont.querySelectorAll('.pista')];
      /* Qué viaja: la selección entera si la fila cogida está en ella, o solo
       * la fila si no. En los dos casos en orden de lista y sin repetidos. */
      bloqueIdx = (filasDeBloque ? filasDeBloque(cont, fila) : [fila])
        .map((f) => filas.indexOf(f))
        .filter((i) => i >= 0)
        .sort((a, b) => a - b);
      if (!bloqueIdx.length) bloqueIdx = [filas.indexOf(fila)];
      bloque = bloqueIdx.map((i) => filas[i]);
      hueco = bloqueIdx[0];   // de salida, el hueco que el bloque ya ocupa
      alto = fila.getBoundingClientRect().height;
      cont.classList.add('reordenando');
      fila.classList.add('cogida');
      /* Capturar el puntero es lo que permite salirse de la fila —y de la
       * lista— sin perder el arrastre a mitad. */
      fila.setPointerCapture(idPuntero);
      /* Con las filas sueltas, el bloque se reúne ya al armarse: sin esta
       * primera pasada, arrastrar unos píxeles y soltar en el mismo hueco
       * juntaría las filas de verdad pero sin haberlas enseñado juntarse. */
      colocarHuecos();
    }

    if (arrastrandoFuera) { moverFuera(e); return; }

    for (const f of bloque) f.style.transform = `translateY(${dy}px)`;

    /* A qué hueco iría el bloque si se soltara aquí: se redondea cuántas
     * alturas de fila se ha movido su fila de arriba, sin salirse de la lista,
     * y el hueco se calcula como el sitio del bloque ya reunido. */
    const salto = Math.round(dy / alto);
    const arriba = Math.max(0, Math.min(filas.length - bloque.length, bloqueIdx[0] + salto));
    const nuevo = arriba <= bloqueIdx[0] ? arriba : arriba + bloque.length;
    if (nuevo !== hueco) {
      hueco = nuevo;
      colocarHuecos();
    }
  });

  /* Arranca el gesto de sacar la fila. Se captura el puntero igual que en el
   * reordenar: aunque el fantasma vaya a aparecer sobre la barra lateral, los
   * eventos siguen retargeteados a `fila` —que sigue colgando de `raiz`—, así
   * que `pointermove`/`pointerup` no dejan de oírse por salir del contenedor
   * de la lista. */
  function iniciarFuera(e) {
    arrastrandoFuera = true;
    cont.classList.add('arrastrando-fuera');
    fila.classList.add('arrastre-fuera');
    fila.setPointerCapture(idPuntero);
    pintarFantasma(fila);
    if (alArmarFuera) alArmarFuera(fila);
    moverFuera(e);
  }

  function moverFuera(e) {
    fantasma.style.left = e.clientX + 'px';
    fantasma.style.top = e.clientY + 'px';

    /* El fantasma no recibe eventos —`pointer-events: none` en su CSS—, así
     * que esto ve la fila de la barra lateral que hay DEBAJO, no el propio
     * fantasma que se le está pintando encima en ese mismo punto. */
    const bajo = document.elementFromPoint(e.clientX, e.clientY);
    // Quien decide qué vale como destino necesita saber también QUÉ se
    // arrastra —una pista o la tarjeta de un álbum—, así que se le pasa `fila`.
    const nuevo = objetivoFuera ? objetivoFuera(bajo, fila) : null;
    if (nuevo !== destinoFuera) {
      if (destinoFuera) destinoFuera.classList.remove('destino-arrastre');
      destinoFuera = nuevo;
      if (destinoFuera) destinoFuera.classList.add('destino-arrastre');
    }
  }

  // Título (y carátula, si la trae a mano) de lo que se está sacando: una
  // fila de pista o la tarjeta de un álbum, cada una con sus propias clases.
  // `rotuloFuera`, si está, manda sobre el título: es lo que deja decir «8
  // canciones» cuando se arrastra una selección entera.
  function pintarFantasma(f) {
    fantasma.innerHTML = '';
    const img = f.querySelector('.pista-mini') || f.querySelector('.tarjeta-arte img');
    if (img && img.currentSrc) {
      const im = document.createElement('img');
      im.src = img.currentSrc;
      im.alt = '';
      fantasma.appendChild(im);
    }
    const rotulo = document.createElement('span');
    const texto = rotuloFuera ? rotuloFuera(f) : null;
    const t = f.querySelector('.pista-t') || f.querySelector('.tarjeta-t');
    rotulo.textContent = texto != null ? texto : (t ? t.textContent : '');
    fantasma.appendChild(rotulo);
    fantasma.hidden = false;
  }

  /* Las filas que NO viajan se apartan para dejar sitio al bloque. Cada una se
   * coloca donde le toca en el orden final —el mismo `reordenarBloque` que
   * calcula los movimientos del servidor—, así que las de dentro del tramo se
   * juntan y las de fuera se quedan, sin casos especiales por contigüidad. Las
   * del bloque no se tocan aquí: siguen al puntero. */
  function colocarHuecos() {
    const final = reordenarBloque(filas, bloque, hueco).orden;
    for (let i = 0; i < filas.length; i++) {
      const f = filas[i];
      if (bloque.includes(f)) continue;
      const destino = final.indexOf(f);
      f.style.transform = destino === i ? '' : `translateY(${(destino - i) * alto}px)`;
    }
  }

  /* Olvidar el apunte del `pointerdown` sin haber llegado a arrastrar nada.
   * No toca ninguna clase ni el fantasma porque no hay nada puesto todavía. */
  function olvidar() {
    fila = null; cont = null; filas = []; bloque = []; bloqueIdx = []; idPuntero = null;
  }

  /* `soltar` atiende el `pointerup` Y el `pointercancel`, que NO significan lo
   * mismo: un cancel es el sistema abortando el gesto —otro puntero, un gesto
   * del sistema operativo, el dispositivo perdiendo el foco—, o sea justo lo
   * contrario de soltar a propósito. Tratarlos igual hacía que un cancel con el
   * fantasma encima de una playlist ESCRIBIERA en Plex sin que nadie hubiera
   * soltado nada. Cancelado, el reordenar se queda donde estaba (se descarta el
   * hueco) y el lateral se abandona por el mismo camino que el Escape. */
  function soltar(e) {
    if (!fila) return;
    if (e && e.pointerId != null && idPuntero != null && e.pointerId !== idPuntero) return;
    const cancelado = !!e && e.type === 'pointercancel';
    if (arrastrandoFuera) {
      if (cancelado) cancelarFuera(); else soltarFuera();
      return;
    }

    const f = fila, c = cont, hubo = arrastrando;
    const bl = bloque, bi = bloqueIdx;
    const destino = cancelado ? null : hueco;
    const paso = hubo && destino != null ? reordenarBloque(filas, bl, destino) : null;

    for (const x of filas) x.style.transform = '';
    f.style.transform = '';
    f.classList.remove('cogida');
    c.classList.remove('reordenando');
    if (idPuntero != null && f.hasPointerCapture && f.hasPointerCapture(idPuntero)) {
      f.releasePointerCapture(idPuntero);
    }
    fila = null; cont = null; filas = []; bloque = []; bloqueIdx = []; arrastrando = false; idPuntero = null;

    if (!paso || !paso.movimientos.length) return;

    /* El clic que viene detrás del pointerup se traga: si no, soltar una fila
     * encima del sitio del play la pondría a sonar. */
    c.addEventListener('click', tragarClic, { capture: true, once: true });
    setTimeout(() => c.removeEventListener('click', tragarClic, { capture: true }), 0);

    // El DOM se reordena aquí, una sola vez, con el bloque entero.
    reordenarFilas(c, paso.orden);
    renumerar(c);

    alSoltar(c, bi, destino);
  }
  function tragarClic(e) { e.stopPropagation(); e.preventDefault(); }

  /* Soltar el gesto de sacar la fila. Con destino válido (`destinoFuera`, ya
   * calculado en cada `moverFuera`) se avisa a quien montó esto; sin él, el
   * gesto se abandona sin decir nada —soltar en el vacío no es un error—. La
   * captura del puntero SÍ se libera aquí, a diferencia de `cancelarFuera`:
   * este `soltar` corre dentro de un `pointerup`/`pointercancel` de verdad, así
   * que el clic que genera ya retargetea a `f` pase lo que pase después. */
  function soltarFuera() {
    const f = fila, c = cont, d = destinoFuera;
    fantasma.hidden = true;
    fantasma.innerHTML = '';
    if (d) d.classList.remove('destino-arrastre');
    f.classList.remove('arrastre-fuera');
    c.classList.remove('arrastrando-fuera');
    if (idPuntero != null && f.hasPointerCapture && f.hasPointerCapture(idPuntero)) {
      f.releasePointerCapture(idPuntero);
    }
    fila = null; cont = null; idPuntero = null; arrastrandoFuera = false; destinoFuera = null;
    if (alTerminarFuera) alTerminarFuera();

    // Mismo motivo que en el reordenar: sin tragarlo, el clic pondría a sonar la pista de origen.
    c.addEventListener('click', tragarClic, { capture: true, once: true });
    setTimeout(() => c.removeEventListener('click', tragarClic, { capture: true }), 0);

    if (d && alSoltarFuera) alSoltarFuera(f, d);
  }

  /* El final del gesto se escucha en `document` y no en `raiz`. Con un arrastre
   * de verdad daría igual —la captura del puntero manda los eventos a la fila,
   * que cuelga de `raiz`—, pero entre el `pointerdown` y el umbral todavía no
   * hay captura: soltar ahí fuera de la vista (en la barra de abajo, en el
   * hueco de debajo de la lista, fuera de la ventana) no llegaba nunca y dejaba
   * el apunte armado. Ver el porqué largo en el `pointermove`. */
  document.addEventListener('pointerup', soltar);
  document.addEventListener('pointercancel', soltar);

  /* ESCAPE abandona un arrastre a medias. El de reordenar ya se cancela solo
   * descartando el hueco: el puntero no ha salido de la lista, así que soltar
   * tal cual —sin mover nada— es indistinguible de un clic que no llegó a ser
   * arrastre. El de sacar la fila es distinto: puede acabar con el
   * puntero lejos de donde empezó —sobre la barra lateral, o sobre cualquier
   * otra cosa—, así que además de limpiar el fantasma hace falta tragarse el
   * clic que la liberación de la captura deja suelto, caiga donde caiga; por
   * eso `cancelarFuera` no reutiliza `soltarFuera` ni su tragón de clics de
   * `cont` sirve aquí. */
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || !fila) return;
    if (arrastrando) { hueco = null; soltar(); return; }
    if (arrastrandoFuera) { cancelarFuera(); return; }
    // El pointerdown estaba armado pero ningún gesto había entrado todavía.
    olvidar();
  });

  function cancelarFuera() {
    const f = fila, c = cont, d = destinoFuera;
    fantasma.hidden = true;
    fantasma.innerHTML = '';
    if (d) d.classList.remove('destino-arrastre');
    f.classList.remove('arrastre-fuera');
    c.classList.remove('arrastrando-fuera');
    fila = null; cont = null; idPuntero = null; arrastrandoFuera = false; destinoFuera = null;
    if (alTerminarFuera) alTerminarFuera();

    /* La captura NO se libera aquí, a propósito: el botón del ratón puede
     * seguir apretado, y hasta que no llegue su `pointerup` de verdad el
     * fantasma no debe reaparecer ni el gesto reiniciarse por un `pointermove`
     * suelto. Cuando ese `pointerup` llegue, este módulo ya tiene `fila` a
     * `null` y no hace nada con él —pero el CLIC que genera sigue yendo, por la
     * captura, a un elemento que ya no reconocemos como el nuestro, así que se
     * traga aparte, en `document`, sin dar por hecho dónde va a caer.
     *
     * Y se arma AL SOLTAR, no ahora: entre el Escape y el `pointerup` puede
     * pasar un rato largo —lo que el usuario tarde en levantar el dedo—, así
     * que un tragón puesto aquí con el `setTimeout` de siempre se habría
     * quitado solo mucho antes de que el clic llegara, y puesto sin él se
     * quedaría esperando para siempre a comerse un clic legítimo. Desde el
     * `pointerup` sí vale el truco de la casa: el clic viene detrás, en la
     * misma tanda de eventos.
     *
     * Y se espera a los DOS finales posibles, no solo al `pointerup`: si lo que
     * llega es un `pointercancel` —el sistema abortando el gesto—, ese
     * `pointerup` ya no va a venir nunca, y un tragón esperándolo se lo comería
     * al siguiente clic de verdad, que sí lleva su clic detrás. Ese clic
     * perdido —abrir un disco, darle al play— no tendría ninguna explicación. */
    const armarTragon = (ev) => {
      document.removeEventListener('pointerup', armarTragon, true);
      document.removeEventListener('pointercancel', armarTragon, true);
      if (ev.type === 'pointercancel') return;   // no hay clic detrás de un cancel
      document.addEventListener('click', tragarClic, { capture: true, once: true });
      setTimeout(() => document.removeEventListener('click', tragarClic, { capture: true }), 0);
    };
    document.addEventListener('pointerup', armarTragon, true);
    document.addEventListener('pointercancel', armarTragon, true);
  }
}

/* Pone las filas de una lista en el orden que se le da, sin repintar y sin
 * anclarse en ninguna de ellas: se recolocan TODAS al final en ese orden, así
 * que da igual dónde cayera cada una antes —anclar en una fila del propio
 * conjunto deja la lista en otro orden—. Lo usan el arrastre al soltar y el
 * deshacer; `comprobarMismosNodos` lanza si el contenedor y el orden pedido no
 * traen las mismas filas, para no dejar la lista a medias. */
export function reordenarFilas(cont, filas) {
  const actuales = [...cont.querySelectorAll('.pista')];
  for (const f of comprobarMismosNodos(actuales, filas)) cont.appendChild(f);
}

/* Después de mover, los números de pista y el índice de cada fila dejan de
 * corresponderse con su sitio. Se rehacen sobre el DOM, sin repintar. */
export function renumerar(cont) {
  const filas = [...cont.querySelectorAll('.pista')];
  filas.forEach((f, i) => {
    f.dataset.i = i;
    const n = f.querySelector('.pista-n .n');
    if (n) n.textContent = i + 1;
  });
}
