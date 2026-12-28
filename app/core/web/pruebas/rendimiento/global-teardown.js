import fs from 'node:fs';

import { dormir, ESTADO } from './apoyo.js';

function vivo(pid) {
	try {
		process.kill(pid, 0);
		return true;
	} catch {
		return false;
	}
}

export default async function globalTeardown() {
	if (!fs.existsSync(ESTADO)) return;
	let estado;
	try {
		estado = JSON.parse(fs.readFileSync(ESTADO, 'utf8'));
	} catch {
		return;
	}
	const pids = [estado.mirrorPid, estado.corePid, estado.workerPid].filter((pid) => Number.isInteger(pid));
	for (const pid of pids) {
		if (!vivo(pid)) continue;
		try {
			process.kill(pid, 'SIGTERM');
		} catch {
			// Ya terminó.
		}
	}
	const fin = Date.now() + 5000;
	while (Date.now() < fin && pids.some(vivo)) {
		await dormir(100);
	}
	for (const pid of pids) {
		if (!vivo(pid)) continue;
		try {
			process.kill(pid, 'SIGKILL');
		} catch {
			// Ya terminó.
		}
	}
}
