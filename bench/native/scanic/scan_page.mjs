// node scan_page.mjs DETECTOR DIR runs scanic 1.8.0 (package.json, package-lock.json) on DIR/<n>.ppm for the bench
// (bench/native/scan_parts.py, devkit v0.17.0 gearbench): DETECTOR is classical or ml (scanic-ml 0.2.0). It prints
// "result <n> found x y x y x y x y <confidence>" or "result <n> none <confidence>" once per file, minimum confidence
// 0.5 as the Gear's default, then per run "value <ns> <cpu-ns> <B>", B the growth of V8's heap over a run with the
// collector forced before it (node --expose-gc), and with GEARBENCH_MEM=1 "mem <bytes>".
import { readFileSync, existsSync } from 'node:fs';
import { Canvas, ImageData } from '@napi-rs/canvas';
import { scanDocument } from 'scanic';

// scanic draws on a canvas, which Node.js lacks: @napi-rs/canvas 1.2.1 (Skia) stands in for the browser's.
globalThis.OffscreenCanvas = Canvas;
globalThis.ImageData = ImageData;

const [detector, dir] = process.argv.slice(2);

function readPPM(path) {
  const b = readFileSync(path);
  let pos = 0;
  const token = () => {
    while (b[pos] === 0x20 || b[pos] === 0x0a || b[pos] === 0x0d || b[pos] === 0x09) pos++;
    const start = pos;
    while (!(b[pos] === 0x20 || b[pos] === 0x0a || b[pos] === 0x0d || b[pos] === 0x09)) pos++;
    return b.subarray(start, pos).toString();
  };
  if (token() !== 'P6') throw new Error(`${path}: not a binary PPM`);
  const width = Number(token()), height = Number(token());
  token();
  pos++;
  const rgb = b.subarray(pos, pos + width * height * 3);
  const data = new Uint8ClampedArray(width * height * 4);
  for (let i = 0, j = 0; i < rgb.length; i += 3, j += 4) {
    data[j] = rgb[i]; data[j + 1] = rgb[i + 1]; data[j + 2] = rgb[i + 2]; data[j + 3] = 255;
  }
  return new ImageData(data, width, height);
}

const images = [];
for (let n = 0; existsSync(`${dir}/${n}.ppm`); n++) images.push(readPPM(`${dir}/${n}.ppm`));
const opts = { mode: 'detect', detector, minDetectionConfidence: 0.5 };
if (detector === 'ml') {
  const base = new URL('./node_modules/scanic-ml/dist/', import.meta.url);
  opts.ml = { modelBytes: readFileSync(new URL('doccornernet_lean.ort', base)), wasmPaths: base.href, numThreads: 1 };
}
const run = (img) => scanDocument(img, opts);

for (const [n, img] of images.entries()) {
  const r = await run(img);
  const c = r.corners;
  if (r.success && c) {
    const p = [c.topLeft, c.topRight, c.bottomRight, c.bottomLeft].map((q) => `${q.x} ${q.y}`).join(' ');
    console.log(`result ${n} found ${p} ${r.confidence ?? r.score}`);
  } else {
    console.log(`result ${n} none ${r.confidence ?? r.score}`);
  }
}
if (process.env.GEARBENCH_MEM === '1') {
  globalThis.gc();
  const before = process.memoryUsage().heapUsed;
  for (const img of images) await run(img);
  globalThis.gc();
  console.log(`mem ${process.memoryUsage().heapUsed - before}`);
}
const count = Number(process.env.GEARBENCH_COUNT ?? 5);
for (let k = 0; k < count; k++) {
  globalThis.gc();
  const h0 = process.memoryUsage().heapUsed;
  const c0 = process.cpuUsage();
  const w0 = process.hrtime.bigint();
  for (const img of images) await run(img);
  const wall = Number(process.hrtime.bigint() - w0);
  const c1 = process.cpuUsage(c0);
  const grown = process.memoryUsage().heapUsed - h0;
  const n = images.length;
  console.log(`value ${Math.round(wall / n)} ${Math.round(((c1.user + c1.system) * 1000) / n)} ${Math.round(Math.max(grown, 0) / n)}`);
}
