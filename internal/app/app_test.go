package app

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/exitclock/exitclock/internal/catalog"
	"github.com/exitclock/exitclock/internal/report"
)

const sample = "../../testdata/cur2/sample.csv"

// streams is Exports for in-memory contents, as the browser build passes them.
func streams(named map[string][]byte) Exports {
	return func(yield func(string, io.Reader) error) error {
		for n, b := range named {
			if err := yield(n, bytes.NewReader(b)); err != nil {
				return err
			}
		}
		return nil
	}
}

func TestStreamsMatchFiles(t *testing.T) {
	raw, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(raw)
	zw.Close()

	cat := catalog.Default()
	fromFile, err := Analyse(cat, Files([]string{sample}))
	if err != nil {
		t.Fatal(err)
	}
	fromStream, err := Analyse(cat, streams(map[string][]byte{"export.csv.gz": gz.Bytes()}))
	if err != nil {
		t.Fatal(err)
	}
	if fromFile.Total != fromStream.Total || fromFile.Total == 0 {
		t.Errorf("total from file %v, from gzip stream %v", fromFile.Total, fromStream.Total)
	}
}

func TestReportWeb(t *testing.T) {
	var out strings.Builder
	err := Report(&out, Files([]string{sample}), Options{Source: report.SourceWeb, Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "utm_source=web") {
		t.Error("web report lacks the web UTM source")
	}
}

func TestReportErrors(t *testing.T) {
	for name, opt := range map[string]Options{"bad fx": {FX: "USD"}, "missing file": {}} {
		paths := []string{sample}
		if name == "missing file" {
			paths = []string{"missing.csv"}
		}
		if err := Report(io.Discard, Files(paths), opt); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
