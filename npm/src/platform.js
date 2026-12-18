import path from 'node:path';

const NODE_OS = { darwin: 'darwin', linux: 'linux', win32: 'windows' };
const NODE_ARCH = { x64: 'amd64', arm64: 'arm64' };

export function target(platform, arch) {
	const os = NODE_OS[platform];
	const goarch = NODE_ARCH[arch];
	if (!os || !goarch) {
		throw new Error(`unsupported platform: ${platform}/${arch}`);
	}
	return { os, arch: goarch };
}

export function archiveExt(os) {
	return os === 'windows' ? 'zip' : 'tar.gz';
}

export function assetName(version, os, arch) {
	return `flmnt_${version}_${os}_${arch}.${archiveExt(os)}`;
}

export function binaryName(os) {
	return os === 'windows' ? 'flmnt.exe' : 'flmnt';
}

export function binPath(root, platform, arch) {
	const { os } = target(platform, arch);
	return path.join(root, 'lib', binaryName(os));
}

export function downloadURL(repo, version, asset) {
	return `https://github.com/${repo}/releases/download/v${version}/${asset}`;
}

export function checksumsURL(repo, version) {
	return `https://github.com/${repo}/releases/download/v${version}/flmnt_${version}_checksums.txt`;
}

// Extract the expected sha256 for `asset` from a goreleaser checksums.txt (lines: "<hash>  <asset>").
export function expectedChecksum(checksumsText, asset) {
	for (const line of checksumsText.split('\n')) {
		const [hash, name] = line.trim().split(/\s+/);
		if (name === asset) {
			return hash;
		}
	}
	return null;
}

export function shouldInstall(version, env) {
	if (env.FLMNT_SKIP_DOWNLOAD) {
		return false;
	}
	return !version.includes('-dev');
}

/**
 * Moves a file into place: a rename, or, when the rename crosses filesystems (EXDEV, as from a tmpfs /tmp on Linux),
 * a copy and then an unlink of the source. Any other failure is thrown.
 */
export function moveFile(from, to, fs) {
	try {
		fs.renameSync(from, to);
	} catch (err) {
		if (err?.code !== 'EXDEV') throw err;
		fs.copyFileSync(from, to);
		fs.unlinkSync(from);
	}
}

/**
 * The shim's message when the binary is missing: the binary is downloaded by the package's install script, which npm 12
 * blocks for a package not named in allow-scripts, so the remedy is the reinstall that allows it.
 */
export function missingBinaryMessage() {
	return (
		'flmnt binary not found: it is downloaded by this package\'s install script, which npm 12 and later block unless ' +
		'the package is allowed. Reinstall with `npm install -g @mmmnt/flmnt --allow-scripts=@mmmnt/flmnt`.'
	);
}
