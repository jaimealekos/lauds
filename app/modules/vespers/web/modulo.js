// Módulo web de vespers: la web de orxata dentro del armazón, servida por lauds
// (/api/vespers/web/) para que funcione igual en el navegador y en la app.
const WEB_ORXATA = '/api/vespers/web/';
const CLAVE_AVISO = 'lauds.vespers.aviso';

// Sin almacenamiento (navegación privada) el aviso sale en cada visita.
function avisoAceptado() {
	try {
		return globalThis.localStorage.getItem(CLAVE_AVISO) === '1';
	} catch {
		return false;
	}
}

function recordarAviso() {
	try {
		globalThis.localStorage.setItem(CLAVE_AVISO, '1');
	} catch (error) {
		console.warn('No se pudo recordar el aviso de Descargas:', error);
	}
}

function crearMarco(documento, ctx) {
	const marco = documento.createElement('iframe');
	marco.className = 'vespers-marco';
	marco.title = ctx.t('vespers.menu');
	marco.src = WEB_ORXATA;
	return marco;
}

function crearAviso(documento, ctx, alAceptar) {
	const aviso = documento.createElement('section');
	aviso.className = 'vacio vespers-aviso';
	const titulo = documento.createElement('h1');
	titulo.className = 'vacio-titulo';
	titulo.textContent = ctx.t('vespers.aviso.titulo');
	const cuerpo = documento.createElement('p');
	cuerpo.className = 'vacio-texto';
	cuerpo.textContent = ctx.t('vespers.aviso.cuerpo');
	const boton = documento.createElement('button');
	boton.type = 'button';
	boton.className = 'btn primary';
	boton.textContent = ctx.t('vespers.aviso.aceptar');
	boton.addEventListener('click', alAceptar);
	aviso.append(titulo, cuerpo, boton);
	return aviso;
}

export default {
	id: 'vespers',
	rutas: [
		{
			nombre: 'descargas',
			clase: 'vespers-activo',
			analizar(pathname) {
				return pathname === '/descargas' ? { nombre: 'descargas' } : null;
			},
			montar(contenedor, ruta, ctx) {
				const documento = ctx.documento || globalThis.document;
				const abrir = () => contenedor.replaceChildren(crearMarco(documento, ctx));
				if (avisoAceptado()) {
					abrir();
				} else {
					contenedor.replaceChildren(crearAviso(documento, ctx, () => {
						recordarAviso();
						abrir();
					}));
				}
				return {
					desmontar() {
						contenedor.replaceChildren();
					},
				};
			},
			titulo(ruta, ctx) {
				return ctx.t('vespers.menu');
			},
		},
	],
	menu: [
		{ clave: 'vespers.menu', ruta: '/descargas', icono: 'descargas', orden: 40 },
	],
	aportaciones: {},
};
