// Troceo de trabajo para no bloquear el hilo principal más de 8 ms seguidos.
const LIMITE_MILISEGUNDOS = 8;

// Presupuesto compartido entre todos los troceos en curso: si varios trocean
// a la vez, entre todos no trabajan más de 8 ms seguidos sin ceder.
let inicioTramo = null;
let cediendo = null;
let colaPresupuesto = Promise.resolve();

function ahora() {
	const rendimiento = globalThis.performance;
	if (rendimiento && typeof rendimiento.now === 'function') return rendimiento.now();
	return Date.now();
}

// Se cede con una tarea normal (scheduler.postTask, prioridad por defecto) y
// no con scheduler.yield(): Chromium pone las continuaciones de yield() por
// delante de las demás tareas, y el trabajo de fondo dejaba sin turno a los
// onload de las imágenes y a la red hasta terminar. Chromium y WebView2 tienen
// postTask; setTimeout queda para Node (pruebas) y navegadores sin él.
function ceder() {
	const planificador = globalThis.scheduler;
	if (planificador && typeof planificador.postTask === 'function') {
		return planificador.postTask(() => {});
	}
	return new Promise((resolve) => setTimeout(resolve, 0));
}

async function cederCompartido() {
	if (!cediendo) {
		cediendo = Promise.resolve(ceder()).then(() => {
			cediendo = null;
			inicioTramo = ahora();
		}, (error) => {
			cediendo = null;
			inicioTramo = ahora();
			throw error;
		});
	}
	await cediendo;
}

function presupuestoAgotado() {
	const instante = ahora();
	if (inicioTramo === null || instante < inicioTramo) inicioTramo = instante;
	return instante - inicioTramo >= LIMITE_MILISEGUNDOS;
}

export async function conPresupuesto(fn) {
	const anterior = colaPresupuesto;
	let liberar;
	colaPresupuesto = new Promise((resolve) => {
		liberar = resolve;
	});
	await anterior;
	try {
		while (presupuestoAgotado()) {
			await cederCompartido();
		}
		return await fn();
	} finally {
		liberar();
	}
}

export async function trocear(lista, fn) {
	if (!lista || !lista.length) return;
	const total = lista.length;
	for (let i = 0; i < total; i++) {
		while (presupuestoAgotado()) {
			await cederCompartido();
		}
		fn(lista[i], i, lista);
	}
}
