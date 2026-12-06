//go:build js && wasm

// Command exitclock-wasm is the browser build. It sets a global "exitclock"
// object and then waits; the page calls it from a web worker (web/worker.js).
// Files are read from the page's own File objects as streams: nothing is
// uploaded and the build makes no network calls.
//
//	exitclock.version                         release version
//	exitclock.questions()                     readiness questions as JSON
//	exitclock.report(files, answers, onRead)  Promise of the HTML report;
//	                                          answers is "" or "infra=2,...",
//	                                          onRead(bytes) reports progress
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"syscall/js"
	"time"

	"github.com/exitclock/exitclock/internal/app"
	"github.com/exitclock/exitclock/internal/readiness"
	"github.com/exitclock/exitclock/internal/report"
)

func main() {
	questions, _ := json.Marshal(readiness.Questions)
	js.Global().Set("exitclock", js.ValueOf(map[string]any{
		"version":   app.Version,
		"questions": js.FuncOf(func(js.Value, []js.Value) any { return string(questions) }),
		"report":    js.FuncOf(reportFunc),
	}))
	select {}
}

// reportFunc runs the report in a goroutine, because reading a stream waits
// on JS promises and a callback must not block.
func reportFunc(_ js.Value, args []js.Value) any {
	return promise(func() (any, error) {
		if len(args) < 1 {
			return nil, errors.New("report(files, answers, onRead): no files")
		}
		files, onRead := args[0], js.Undefined()
		var answers readiness.Answers
		if len(args) > 1 && args[1].Truthy() {
			var err error
			if answers, err = readiness.ParseAnswers(args[1].String()); err != nil {
				return nil, err
			}
		}
		if len(args) > 2 {
			onRead = args[2]
		}
		var out strings.Builder
		err := app.Report(&out, blobs(files, onRead), app.Options{Answers: answers, Source: report.SourceWeb, Now: time.Now()})
		return out.String(), err
	})
}

// blobs is app.Exports for an array of File or Blob objects.
func blobs(files, onRead js.Value) app.Exports {
	return func(yield func(string, io.Reader) error) error {
		n := files.Length()
		if n == 0 {
			return errors.New("no files selected")
		}
		read := 0
		for i := range n {
			f := files.Index(i)
			s := &stream{reader: f.Call("stream").Call("getReader"), onChunk: func(b int) {
				read += b
				if onRead.Type() == js.TypeFunction {
					onRead.Invoke(read)
				}
			}}
			if err := yield(f.Get("name").String(), s); err != nil {
				s.cancel()
				return err
			}
		}
		return nil
	}
}

// stream is an io.Reader over a ReadableStream reader of Uint8Array chunks.
type stream struct {
	reader  js.Value
	buf     []byte
	done    bool
	onChunk func(int)
}

// cancel stops a stream that was not read to the end, ignoring the result.
func (s *stream) cancel() {
	if !s.done {
		s.reader.Call("cancel").Call("catch", noop)
	}
}

var noop = js.FuncOf(func(js.Value, []js.Value) any { return nil })

func (s *stream) Read(p []byte) (int, error) {
	for len(s.buf) == 0 {
		if s.done {
			return 0, io.EOF
		}
		res, err := await(s.reader.Call("read"))
		if err != nil {
			return 0, err
		}
		if res.Get("done").Bool() {
			s.done = true
			continue
		}
		chunk := res.Get("value")
		s.buf = make([]byte, chunk.Length())
		js.CopyBytesToGo(s.buf, chunk)
		s.onChunk(len(s.buf))
	}
	n := copy(p, s.buf)
	s.buf = s.buf[n:]
	return n, nil
}

// await blocks the calling goroutine until p settles.
func await(p js.Value) (js.Value, error) {
	type result struct {
		v   js.Value
		err error
	}
	ch := make(chan result, 1)
	then := js.FuncOf(func(_ js.Value, a []js.Value) any { ch <- result{v: a[0]}; return nil })
	catch := js.FuncOf(func(_ js.Value, a []js.Value) any { ch <- result{err: jsError(a[0])}; return nil })
	defer then.Release()
	defer catch.Release()
	p.Call("then", then, catch)
	r := <-ch
	return r.v, r.err
}

// promise runs fn in a goroutine and settles a JS Promise with its result.
func promise(fn func() (any, error)) js.Value {
	var executor js.Func
	executor = js.FuncOf(func(_ js.Value, a []js.Value) any {
		resolve, reject := a[0], a[1]
		go func() {
			defer executor.Release()
			defer func() {
				if r := recover(); r != nil { // settle the promise instead of hanging the page
					reject.Invoke(js.Global().Get("Error").New(fmt.Sprint("internal error: ", r)))
				}
			}()
			v, err := fn()
			if err != nil {
				reject.Invoke(js.Global().Get("Error").New(err.Error()))
				return
			}
			resolve.Invoke(v)
		}()
		return nil
	})
	return js.Global().Get("Promise").New(executor)
}

func jsError(v js.Value) error {
	if v.Type() == js.TypeObject && v.Get("message").Type() == js.TypeString {
		return errors.New(v.Get("message").String())
	}
	return errors.New(v.String())
}
