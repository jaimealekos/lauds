// Cargador de pruebas: resuelve las rutas absolutas de la web (/js/... y /<id>/...).
import { register } from 'node:module';
import fs from 'node:fs';

const RAIZ = new URL('../../../', import.meta.url);

export async function resolve(specifier, context, nextResolve) {
	if (specifier.startsWith('/js/')) {
		const destino = new URL(`core/web/js/${specifier.slice('/js/'.length)}`, RAIZ);
		return { url: destino.href, shortCircuit: true };
	}
	if (specifier.startsWith('/')) {
		const partes = specifier.split('/');
		const modulo = partes[1];
		const resto = partes.slice(2).join('/');
		if (modulo && modulo !== 'js' && resto) {
			const base = new URL(`modules/${modulo}/web/`, RAIZ);
			const destino = new URL(resto, base);
			if (fs.existsSync(destino)) {
				return { url: destino.href, shortCircuit: true };
			}
		}
	}
	return nextResolve(specifier, context);
}

if (!import.meta.url.includes('cargador-hook=1')) {
	register(import.meta.url + '?cargador-hook=1');
}
