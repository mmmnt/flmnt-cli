import { describe, it, expect } from 'vitest';
import { moveFile, missingBinaryMessage } from '../src/platform.js';

// fakeFS records what moveFile asks of the filesystem; renameError, when set, is what rename throws.
function fakeFS(renameError) {
	const calls = [];
	return {
		calls,
		renameSync: (from, to) => {
			calls.push(['rename', from, to]);
			if (renameError) throw renameError;
		},
		copyFileSync: (from, to) => calls.push(['copy', from, to]),
		unlinkSync: (p) => calls.push(['unlink', p]),
	};
}

function fsError(code) {
	return Object.assign(new Error(`${code}: simulated`), { code });
}

describe('moveFile', () => {
	it('renames when the source and destination share a filesystem', () => {
		const fs = fakeFS();
		moveFile('/tmp/flmnt-x/flmnt', '/pkg/lib/flmnt', fs);
		expect(fs.calls).toEqual([['rename', '/tmp/flmnt-x/flmnt', '/pkg/lib/flmnt']]);
	});
	// v2.4.1: on Linux /tmp is often a tmpfs of its own, where rename fails EXDEV across filesystems
	it('copies then unlinks when the rename crosses filesystems (EXDEV)', () => {
		const fs = fakeFS(fsError('EXDEV'));
		moveFile('/tmp/flmnt-x/flmnt', '/pkg/lib/flmnt', fs);
		expect(fs.calls).toEqual([
			['rename', '/tmp/flmnt-x/flmnt', '/pkg/lib/flmnt'],
			['copy', '/tmp/flmnt-x/flmnt', '/pkg/lib/flmnt'],
			['unlink', '/tmp/flmnt-x/flmnt'],
		]);
	});
	it('passes any other rename failure through', () => {
		const fs = fakeFS(fsError('EACCES'));
		expect(() => moveFile('/a', '/b', fs)).toThrow('EACCES');
		expect(fs.calls).toHaveLength(1);
	});
});

describe('missingBinaryMessage', () => {
	// v2.4.1: npm 12 blocks a dependency's install scripts unless allowed, so a bare reinstall leaves the binary missing
	it('names the reinstall that allows the install script', () => {
		expect(missingBinaryMessage()).toContain('npm install -g @mmmnt/flmnt --allow-scripts=@mmmnt/flmnt');
	});
});
