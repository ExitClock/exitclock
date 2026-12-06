// Web worker for the browser build. The page posts File objects; this worker
// reads them with the WebAssembly build and posts back the HTML report. It
// fetches only exitclock.wasm and wasm_exec.js from its own folder. The server
// must send exitclock.wasm as application/wasm (instantiateStreaming needs it).
//
// Messages in:  {type: "questions"} | {type: "report", files: File[], answers: ""}
// Messages out: {type: "questions", json} | {type: "progress", bytes}
//               {type: "report", html} | {type: "error", message}
importScripts("wasm_exec.js");

const go = new Go();
const ready = WebAssembly.instantiateStreaming(fetch("exitclock.wasm"), go.importObject)
  .then((r) => { go.run(r.instance); return self.exitclock; });

self.onmessage = async (e) => {
  try {
    const ec = await ready;
    if (e.data.type === "questions") {
      postMessage({ type: "questions", json: ec.questions(), version: ec.version });
      return;
    }
    const html = await ec.report(e.data.files, e.data.answers || "", (bytes) => postMessage({ type: "progress", bytes }));
    postMessage({ type: "report", html });
  } catch (err) {
    postMessage({ type: "error", message: String((err && err.message) || err) });
  }
};
