// Detección de lo que puede reproducir el navegador (video y audio).
const TIPOS_VIDEO = [
	['h264', 'video/mp4; codecs="avc1.640028"'],
	['hevc', 'video/mp4; codecs="hvc1.1.6.L120.90"'],
	['hevc10', 'video/mp4; codecs="hvc1.2.4.L120.90"'],
	['vp9', 'video/mp4; codecs="vp09.00.10.08"'],
	['av1', 'video/mp4; codecs="av01.0.05M.08"'],
];

const TIPOS_AUDIO = [
	['aac', 'audio/mp4; codecs="mp4a.40.2"'],
	['mp3', 'audio/mpeg'],
	['opus', 'audio/mp4; codecs="opus"'],
	['flac', 'audio/mp4; codecs="flac"'],
	['vorbis', 'audio/webm; codecs="vorbis"'],
	['ac3', 'audio/mp4; codecs="ac-3"'],
	['eac3', 'audio/mp4; codecs="ec-3"'],
];

export function medirCapacidades(
	ms = globalThis.MediaSource,
	video = globalThis.document && typeof globalThis.document.createElement === 'function'
		? globalThis.document.createElement('video')
		: null,
) {
	const soporta = (tipo) => {
		if (ms && typeof ms.isTypeSupported === 'function') {
			try {
				return ms.isTypeSupported(tipo) === true;
			} catch {
				return false;
			}
		}
		if (!video || typeof video.canPlayType !== 'function') return false;
		return video.canPlayType(tipo) === 'probably';
	};
	const nombres = (lista) => lista.filter(([, tipo]) => soporta(tipo)).map(([nombre]) => nombre);
	return {
		video: nombres(TIPOS_VIDEO),
		audio: nombres(TIPOS_AUDIO),
	};
}
