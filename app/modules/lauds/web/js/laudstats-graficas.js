// Las gráficas de laudstats son las del armazón, con los textos de este módulo.

import { crearGraficas } from '/js/graficas.js';
import { texto } from './idiomas.js';

export { ACENTO, FRIO, SERIES, fnum, pasoBonito, tablaHtml } from '/js/graficas.js';

export const { linea, barras, calor, reloj, donut, chispa } = crearGraficas(texto);
