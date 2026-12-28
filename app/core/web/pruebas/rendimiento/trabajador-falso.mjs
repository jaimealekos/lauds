import http from 'node:http';

// Trabajador falso para las pruebas de rendimiento: el núcleo comprueba su
// estado y la vista de compresión pide los trabajos en marcha. No toca la red.
const puerto = Number(process.argv[2]);
if (!Number.isInteger(puerto) || puerto <= 0) {
	console.error('trabajador-falso: falta el puerto');
	process.exit(2);
}

const servidor = http.createServer((req, res) => {
	res.setHeader('Content-Type', 'application/json; charset=utf-8');
	if (req.method === 'GET' && req.url === '/jobs') {
		res.statusCode = 200;
		res.end('[]\n');
		return;
	}
	if (req.method === 'GET' && req.url === '/status') {
		res.statusCode = 200;
		res.end('{"ok":true}\n');
		return;
	}
	res.statusCode = 200;
	res.end('{}\n');
});

servidor.listen(puerto, '127.0.0.1');
process.on('SIGTERM', () => servidor.close(() => process.exit(0)));
process.on('SIGINT', () => servidor.close(() => process.exit(0)));
