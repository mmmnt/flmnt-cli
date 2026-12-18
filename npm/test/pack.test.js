import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync, readdirSync, rmSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { gunzipSync } from 'node:zlib';
import { fileURLToPath } from 'node:url';
import { afterAll, describe, expect, it } from 'vitest';

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)));
const scratch = mkdtempSync(path.join(os.tmpdir(), 'flmnt-pack-'));
afterAll(() => rmSync(scratch, { recursive: true, force: true }));

// tarEntries reads a gzipped tarball's entries: each name (package/<path>) and its permission bits.
function tarEntries(tgz) {
	const tar = gunzipSync(tgz);
	const entries = new Map();
	for (let off = 0; off + 512 <= tar.length; ) {
		const header = tar.subarray(off, off + 512);
		const name = header.subarray(0, 100).toString('utf8').replace(/\0.*$/s, '');
		if (!name) break;
		const prefix = header.subarray(345, 500).toString('utf8').replace(/\0.*$/s, '');
		const mode = parseInt(header.subarray(100, 108).toString('utf8').replace(/\0.*$/s, '').trim(), 8);
		const size = parseInt(header.subarray(124, 136).toString('utf8').replace(/\0.*$/s, '').trim(), 8) || 0;
		entries.set(prefix ? `${prefix}/${name}` : name, mode & 0o777);
		off += 512 + Math.ceil(size / 512) * 512;
	}
	return entries;
}

/*
 * v2.4.1: the published shim was mode 644, so a reinstall into a reused prefix left `flmnt` failing "Permission denied".
 * Every bin target is packed at 0755: the package is packed for real (npm's cache and HOME in a scratch folder, no
 * scripts run) and the tarball's own headers are read.
 */
describe('npm pack', () => {
	it('packs every bin target at mode 0755', () => {
		const env = { ...process.env, HOME: scratch, npm_config_cache: path.join(scratch, 'cache'), npm_config_ignore_scripts: 'true' };
		execFileSync('npm', ['pack', '--pack-destination', scratch], { cwd: root, env, stdio: 'pipe' });
		const tgz = readdirSync(scratch).find((f) => f.endsWith('.tgz'));
		const entries = tarEntries(readFileSync(path.join(scratch, tgz)));
		const pkg = JSON.parse(readFileSync(path.join(root, 'package.json'), 'utf8'));
		const bins = typeof pkg.bin === 'string' ? [pkg.bin] : Object.values(pkg.bin);
		expect(bins.length).toBeGreaterThan(0);
		for (const bin of bins) {
			const entry = `package/${path.posix.normalize(bin)}`;
			expect(entries.has(entry), `${entry} is not in the tarball`).toBe(true);
			expect(entries.get(entry).toString(8), `${entry}'s mode`).toBe('755');
		}
	});
});
