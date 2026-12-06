// Smoke test for the browser build in Node: node web/smoke.mjs DIR CSV
// DIR holds exitclock.wasm and wasm_exec.js. Exits non-zero on failure.
import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";

const [dir, csv] = process.argv.slice(2);
createRequire(import.meta.url)(path.resolve(dir, "wasm_exec.js"));
const go = new Go();
const { instance } = await WebAssembly.instantiate(fs.readFileSync(path.join(dir, "exitclock.wasm")), go.importObject);
go.run(instance);
const ec = globalThis.exitclock;

const check = (ok, msg) => { if (!ok) { console.error("FAIL:", msg); process.exit(1); } };
check(JSON.parse(ec.questions()).length === 5, "five readiness questions");
const data = fs.readFileSync(csv);
let read = 0;
const html = await ec.report([new File([data], path.basename(csv))], "infra=2,apps=3,deploy=2,rebuild=1,restore=1", (b) => { read = b; });
check(read === data.length, `progress reached ${read} of ${data.length} bytes`);
check(html.includes("utm_source=web") && html.includes(">L4<"), "report has web UTM and level");
const err = await ec.report([new File(["a,b\n1,2\n"], "x.csv")], "").then(() => "", (e) => e.message);
check(err.includes("missing required CUR columns"), "bad CSV is rejected: " + err);
console.log("ok: browser build", ec.version);
process.exit(0);
