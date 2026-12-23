// Avatar preparation in the browser: decode → centre-crop square → 256×256 → re-encode. Drawing
// through a canvas drops every byte of the original file, EXIF/GPS included.
import { AVATAR_MAX_BYTES, AVATAR_SIZE, cropRect } from './logic';

export async function prepareAvatar(file: File): Promise<Blob | null> {
	let bmp: ImageBitmap;
	try {
		bmp = await createImageBitmap(file, { imageOrientation: 'from-image' });
	} catch {
		return null;
	}
	try {
		const { sx, sy, size } = cropRect(bmp.width, bmp.height);
		if (!size) return null;
		const canvas = document.createElement('canvas');
		canvas.width = canvas.height = AVATAR_SIZE;
		const ctx = canvas.getContext('2d');
		if (!ctx) return null;
		ctx.imageSmoothingQuality = 'high';
		ctx.drawImage(bmp, sx, sy, size, size, 0, 0, AVATAR_SIZE, AVATAR_SIZE);
		const encode = (type: string, q?: number) =>
			new Promise<Blob | null>((r) => canvas.toBlob(r, type, q));
		let blob = await encode('image/png');
		if (!blob || blob.size > AVATAR_MAX_BYTES) blob = await encode('image/jpeg', 0.85);
		return blob && blob.size <= AVATAR_MAX_BYTES ? blob : null;
	} finally {
		bmp.close();
	}
}
