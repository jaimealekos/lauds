// Piezas compartidas del reproductor: iconos y utilidades de formato.
export const ICONO_VOLVER = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M14.5 5.5 8 12l6.5 6.5" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';
export const ICONO_PLAY = '<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M7 4.8v14.4L20 12 7 4.8Z"/></svg>';
export const ICONO_PAUSA = '<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><rect x="6" y="5" width="4" height="14" rx="1"/><rect x="14" y="5" width="4" height="14" rx="1"/></svg>';
export const ICONO_ATRAS = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M5.5 8.5A8 8 0 1 1 4 14" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/><path d="M4.5 4.5v4.2h4.2" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/><text x="12" y="15.2" text-anchor="middle" font-size="8" font-family="sans-serif" fill="currentColor">10</text></svg>';
export const ICONO_ADELANTE = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M18.5 8.5A8 8 0 1 0 20 14" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/><path d="M19.5 4.5v4.2h-4.2" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/><text x="12" y="15.2" text-anchor="middle" font-size="8" font-family="sans-serif" fill="currentColor">10</text></svg>';
export const ICONO_SILENCIO = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M4 9.5h3.5L12 6v12l-4.5-3.5H4z" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/><path d="m16 9.5 5 5m0-5-5 5" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>';
export const ICONO_VOL_BAJO = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M4 9.5h3.5L12 6v12l-4.5-3.5H4z" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/><path d="M15.5 9.5a4 4 0 0 1 0 5" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>';
export const ICONO_VOL_ALTO = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M4 9.5h3.5L12 6v12l-4.5-3.5H4z" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"/><path d="M15.5 9.5a4 4 0 0 1 0 5M18 7a7.5 7.5 0 0 1 0 10" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>';
export const ICONO_AUDIO = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M5 9v6M10 5v14M15 8v8M20 10v4" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg>';
export const ICONO_SUBS = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2" stroke="currentColor" stroke-width="1.8"/><path d="M7 12h4M7 15h10" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>';
export const ICONO_PANTALLA = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>';
export const ICONO_REINICIAR = '<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M12 5a7 7 0 1 1-6.6 4.7l-1.9-.7A9 9 0 1 0 12 3v2Z"/><path d="M9 3h5v5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>';
export const ICONO_CHECK = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="m5 12.5 4.2 4.2L19 7" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';
export const ICONO_CERRAR = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="m6 6 12 12M18 6 6 18" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>';
export const ICONO_ERROR = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="12" cy="12" r="10" fill="currentColor"/><path d="M12 7v6M12 16.5v.5" stroke="var(--ink-0)" stroke-width="2" stroke-linecap="round"/></svg>';
export const ICONO_NUBE = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M3 3l18 18M7 17h9a4 4 0 0 0 2.5-7.1A5.5 5.5 0 0 0 9 7.5M6.5 9.5A4 4 0 0 0 7 17" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>';
export const ICONO_SPINNER = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="12" cy="12" r="8" stroke="currentColor" stroke-width="2" stroke-dasharray="30 24" stroke-linecap="round"/></svg>';

export function crear(documento, tag, clase, texto) {
	const elemento = documento.createElement(tag);
	if (clase) elemento.className = clase;
	if (texto !== undefined && texto !== null) elemento.textContent = String(texto);
	return elemento;
}

export function mensajeDeError(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

export function esErrorDeRed(error) {
	if (!error) return true;
	if (Number.isFinite(Number(error.status))) return false;
	return true;
}

export function formatearHora(ms, forzarHoras = false) {
	const total = Math.max(0, Math.floor((Number(ms) || 0) / 1000));
	const horas = Math.floor(total / 3600);
	const minutos = Math.floor((total % 3600) / 60);
	const segundos = total % 60;
	const ss = String(segundos).padStart(2, '0');
	if (horas > 0 || forzarHoras) {
		return `${horas}:${String(minutos).padStart(2, '0')}:${ss}`;
	}
	return `${minutos}:${ss}`;
}
