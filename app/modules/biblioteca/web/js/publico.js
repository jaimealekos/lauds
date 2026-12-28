// Única puerta pública a los datos del catálogo para los demás módulos.
export { abrirAlmacen, ErrorAlmacen } from './datos/almacen.js';
export { buscarEnBibliotecas } from './datos/buscar.js';
export { normalizar, fnv32a } from './datos/normalizar.js';
export * from './portada.js';
export { rutaBiblioteca, rutaElemento } from './rutas.js';
