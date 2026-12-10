// Checks that a module uses exnref only in the pattern that can't trigger
// wazero's exception-handling use-after-free
// (https://github.com/wazero/wazero/issues/2522, proposed fix
// https://github.com/wazero/wazero/pull/2523), as required by DeskSafe's
// SPEC-thirdparty TP-8b:
//
//   block (result exnref)            ;; label = @K
//     ... try_table (catch_all_ref … (;@K;)) / (catch_ref … (;@K;)) ...
//   end
//   local.set n                      ;; n is an exnref local
//   local.get n
//   throw_ref
//
// and nowhere else: no exnref in types, globals, tables, imports or exports,
// and no other instruction that touches an exception reference.
//
// Input: the text of `wasm-tools print` (pinned version, see build.yml).
// Usage: node test/exnref/check.mjs module.wat
import { readFileSync } from "node:fs";

const file = process.argv[2];
if (!file) {
  console.error("usage: node check.mjs module.wat");
  process.exit(2);
}
const lines = readFileSync(file, "utf8").split("\n");

// Every line that mentions an exception reference must be accounted for.
const exnLine = /\bexnref\b|\(ref (null )?exn\)|\bexn\b|\bthrow_ref\b|\bcatch_ref\b|\bcatch_all_ref\b/;
const moduleLevel = /^ {2}\((type|global|table|import|export|elem)\b/;
const errors = [];
const ok = new Set(); // line indexes accounted for
const funcs = []; // {start, end, exnLocals} per function
let sites = 0;

const indent = (s) => s.length - s.trimStart().length;
const where = (i) => `line ${i + 1}: ${lines[i].trim()}`;

// Functions start at "  (func" and end before the next one.
const funcStarts = [];
lines.forEach((l, i) => {
  if (/^ {2}\(func\b/.test(l)) funcStarts.push(i);
  if (moduleLevel.test(l) && exnLine.test(l)) errors.push(`exnref at module level, ${where(i)}`);
});

for (let f = 0; f < funcStarts.length; f++) {
  const start = funcStarts[f];
  const end = f + 1 < funcStarts.length ? funcStarts[f + 1] : lines.length;

  // Local indexes: params first (on the func line), then (local …) lines.
  const params = [...lines[start].matchAll(/\(param ([^)]*)\)/g)]
    .flatMap((m) => m[1].trim().split(/\s+/));
  if (params.some((t) => t === "exnref" || t === "exn")) {
    errors.push(`exnref parameter, ${where(start)}`);
  }
  if (/\(result [^)]*exn/.test(lines[start])) errors.push(`exnref result, ${where(start)}`);
  const exnLocals = new Set();
  let n = params.length;
  let i = start + 1;
  for (; i < end && /^\s*\(local\b/.test(lines[i]); i++) {
    for (const t of lines[i].trim().replace(/^\(local\s*/, "").replace(/\)$/, "").split(/\s+/)) {
      if (t === "exnref") exnLocals.add(String(n));
      n++;
    }
    ok.add(i);
  }
  funcs.push({ start, end, exnLocals });

  // Labels of this function: "@K" -> line index of the block that opens it.
  const labels = new Map();
  for (let j = i; j < end; j++) {
    const m = lines[j].match(/;; label = (@\d+)/);
    if (m) labels.set(m[1], j);
  }

  for (let j = i; j < end; j++) {
    for (const c of lines[j].matchAll(/\((catch_ref|catch_all_ref)\b[^)]*\(;(@\d+);\)\)/g)) {
      sites++;
      const target = labels.get(c[2]);
      const fail = (msg) => errors.push(`${c[1]} to ${c[2]}: ${msg}; ${where(j)}`);
      if (target === undefined || !/^\s*block \(result exnref\)/.test(lines[target])) {
        fail("target is not a block (result exnref)");
        continue;
      }
      // The block's end: the next "end" at the block's indentation.
      let e = target + 1;
      while (e < end && !(indent(lines[e]) === indent(lines[target]) && lines[e].trim() === "end")) e++;
      const next = [];
      for (let k = e + 1; k < end && next.length < 3; k++) if (lines[k].trim()) next.push(k);
      const [set, get, thr] = next.map((k) => lines[k].trim());
      const ls = set?.match(/^local\.set (\d+)$/);
      if (e >= end || !ls || get !== `local.get ${ls[1]}` || thr !== "throw_ref") {
        fail("block end is not followed by local.set n; local.get n; throw_ref");
        continue;
      }
      if (!exnLocals.has(ls[1])) {
        fail(`local ${ls[1]} is not an exnref local`);
        continue;
      }
      ok.add(j).add(target).add(next[0]).add(next[1]).add(next[2]);
    }
  }
}

// Anything else that touches an exception reference is not allowed.
lines.forEach((l, i) => {
  if (exnLine.test(l) && !ok.has(i) && !moduleLevel.test(l)) errors.push(`exnref outside the pattern, ${where(i)}`);
});
// local.get n carries no type, so the text check above can't see an exnref
// local used elsewhere: the pattern lines are its only allowed uses.
for (const { start, end, exnLocals } of funcs) {
  if (!exnLocals.size) continue;
  for (let i = start + 1; i < end; i++) {
    const m = lines[i].trim().match(/^local\.(get|set|tee) (\d+)$/);
    if (m && exnLocals.has(m[2]) && !ok.has(i)) errors.push(`exnref local used outside the pattern, ${where(i)}`);
  }
}

if (errors.length) {
  console.error(`exnref check FAILED (TP-8b): ${errors.length} problem(s), ${sites} catch_ref/catch_all_ref site(s)`);
  for (const e of errors) console.error("  " + e);
  process.exit(1);
}
console.log(`exnref check passed (TP-8b): ${sites} catch_ref/catch_all_ref site(s), all in the safe pattern`);
