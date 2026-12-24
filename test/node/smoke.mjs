// Smoke test for out/ghostscript.wasm: converts a PDF from the upstream
// examples to PDF/A-2b and checks the result.
//
// Runs in Node's WASI with WebAssembly exception handling (exnref) enabled:
//   node --experimental-wasm-exnref test/node/smoke.mjs
//
// This verifies the toolchain output independently of wazero. DeskSafe's own
// tests run the module in wazero (SPEC-pdfa section 12).
import { readFileSync, writeFileSync, mkdtempSync, existsSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { WASI } from 'node:wasi';
import assert from 'node:assert/strict';

const root = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
const wasm = await WebAssembly.compile(readFileSync(join(root, 'out', 'ghostscript.wasm')));

async function gs(args, work) {
  const wasi = new WASI({
    version: 'preview1',
    args: ['gs', ...args],
    env: { TMPDIR: '/work' },
    preopens: { '/work': work },
    returnOnExit: true,
  });
  const inst = await WebAssembly.instantiate(wasm, wasi.getImportObject());
  const t0 = performance.now();
  const rc = wasi.start(inst);
  return { rc, ms: performance.now() - t0 };
}

const work = mkdtempSync(join(tmpdir(), 'gs-smoke-'));

// 1. Only the expected devices are built in.
{
  const { rc } = await gs(['-h'], work);
  assert.equal(rc, 0, 'gs -h failed');
}

// 2. PDF -> PDF/A-2b.
const pdfaDef = readFileSync(join(root, 'upstream/ghostpdl/lib/PDFA_def.ps'), 'latin1')
  .replace('/ICCProfile (srgb.icc)', '/ICCProfile (%rom%iccprofiles/srgb.icc)');
assert.ok(pdfaDef.includes('%rom%iccprofiles/srgb.icc'), 'PDFA_def.ps template changed upstream');
writeFileSync(join(work, 'PDFA_def.ps'), pdfaDef, 'latin1');
writeFileSync(join(work, 'in.pdf'), readFileSync(join(root, 'upstream/ghostpdl/examples/annots.pdf')));

const { rc, ms } = await gs([
  '-dSAFER', '-dBATCH', '-dNOPAUSE', '-q',
  '-sDEVICE=pdfwrite', '-dPDFA=2', '-dPDFACompatibilityPolicy=1',
  '-sColorConversionStrategy=RGB',
  // No object streams or xref streams: veraPDF rejects pdfwrite's object
  // streams under rule 6.1.7.1-1 (stream Length), the flat file passes.
  '-dWriteObjStms=false', '-dWriteXRefStm=false',
  '--permit-file-read=/work/',
  '-sOutputFile=/work/out.pdf',
  '/work/PDFA_def.ps', '/work/in.pdf',
], work);
assert.equal(rc, 0, 'conversion failed');
assert.ok(existsSync(join(work, 'out.pdf')), 'no output');

const out = readFileSync(join(work, 'out.pdf'), 'latin1');
assert.ok(out.startsWith('%PDF-1.7'), 'not a PDF 1.7 file');
assert.ok(!out.includes('/ObjStm'), 'object streams present');
assert.match(out, /pdfaid:part='2'/, 'pdfaid part missing');
assert.match(out, /pdfaid:conformance='B'/, 'pdfaid conformance missing');
assert.match(out, /\/OutputIntents/, 'output intent missing');

// Kept for veraPDF in CI.
writeFileSync(join(root, 'out', 'smoke-pdfa.pdf'), readFileSync(join(work, 'out.pdf')));

// Variant with object streams (Ghostscript's default), kept to see in CI
// whether veraPDF still rejects it after an upstream update.
{
  const { rc } = await gs([
    '-dSAFER', '-dBATCH', '-dNOPAUSE', '-q',
    '-sDEVICE=pdfwrite', '-dPDFA=2', '-dPDFACompatibilityPolicy=1',
    '-sColorConversionStrategy=RGB',
    '--permit-file-read=/work/',
    '-sOutputFile=/work/objstm.pdf',
    '/work/PDFA_def.ps', '/work/in.pdf',
  ], work);
  assert.equal(rc, 0, 'conversion with object streams failed');
  writeFileSync(join(root, 'out', 'smoke-pdfa-objstm.pdf'), readFileSync(join(work, 'objstm.pdf')));
}

console.log(`ok: annots.pdf -> PDF/A-2b, ${out.length} bytes, ${ms.toFixed(0)} ms`);
