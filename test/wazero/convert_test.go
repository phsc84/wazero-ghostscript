// Package wazero runs out/ghostscript.wasm in wazero, the runtime DeskSafe
// uses: PDF -> PDF/A-2b with exception handling enabled, one compiled module
// and a fresh instance per conversion (SPEC-pdfa PA-5).
//
// Run after build/build.sh:  cd test/wazero && go test -v ./...
package wazero

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero/api"
)

// pdfaDef is upstream's PDFA_def.ps with the sRGB profile taken from the
// module's built-in resources.
func pdfaDef(t testing.TB) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "upstream", "ghostpdl", "lib", "PDFA_def.ps"))
	if err != nil {
		t.Fatal(err)
	}
	out := bytes.Replace(b, []byte("/ICCProfile (srgb.icc)"), []byte("/ICCProfile (%rom%iccprofiles/srgb.icc)"), 1)
	if bytes.Equal(out, b) {
		t.Fatal("PDFA_def.ps template changed upstream")
	}
	return out
}

func samplePDF(t testing.TB) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "upstream", "ghostpdl", "examples", "annots.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestConvertToPDFA2b(t *testing.T) {
	e, err := newEngine(t, features)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	ctx := context.Background()

	start := time.Now()
	out, stderr, err := e.convert(t, ctx, samplePDF(t))
	if err != nil {
		t.Fatalf("conversion failed: %v\n%s", err, stderr)
	}
	t.Logf("annots.pdf -> %d bytes in %v", len(out), time.Since(start))

	s := string(out)
	for _, want := range []string{"%PDF-1.7", "pdfaid:part='2'", "pdfaid:conformance='B'", "/OutputIntents"} {
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if strings.Contains(s, "/ObjStm") {
		t.Error("output contains object streams")
	}
	// Kept for veraPDF in CI.
	must(t, os.WriteFile(filepath.Join(root, "out", "wazero-pdfa.pdf"), out, 0o644))

	// A second conversion with the same compiled module, in a fresh instance.
	if _, stderr, err := e.convert(t, ctx, samplePDF(t)); err != nil {
		t.Fatalf("second conversion failed: %v\n%s", err, stderr)
	}
}

// Without exception handling the module must be refused at compile time,
// not fail later: documents the runtime requirement (SPEC-thirdparty TP-8a).
func TestRequiresExceptionHandling(t *testing.T) {
	if _, err := newEngine(t, api.CoreFeaturesV2); err == nil {
		t.Fatal("module compiled without exception handling; requirement changed?")
	} else {
		t.Logf("as expected: %v", err)
	}
}

// Cancel: closing on context end stops Ghostscript (SPEC-pdfa PA-8).
func TestCancel(t *testing.T) {
	e, err := newEngine(t, features)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := e.convert(t, ctx, samplePDF(t)); err == nil {
		t.Fatal("conversion finished despite cancel; use a larger input")
	}
}

func BenchmarkConvert(b *testing.B) {
	e, err := newEngine(b, features)
	if err != nil {
		b.Fatal(err)
	}
	in := samplePDF(b)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, stderr, err := e.convert(b, ctx, in); err != nil {
			b.Fatalf("%v\n%s", err, stderr)
		}
	}
}

func TestRenderPages(t *testing.T) {
	e, err := newEngine(t, features)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	start := time.Now()
	pages, err := e.render(t, context.Background(), samplePDF(t), "2", "4", "36")
	if err != nil {
		t.Fatalf("rendering failed: %v", err)
	}
	t.Logf("3 pages in %v", time.Since(start))
	if len(pages) != 3 {
		t.Fatalf("%d pages, want 3", len(pages))
	}
	// Kept in the artifact, to look at or to renew the reference.
	must(t, os.WriteFile(filepath.Join(root, "out", "wazero-page2.ppm"), pages[0], 0o644))
	want, err := os.ReadFile(filepath.Join("testdata", "page2.ppm"))
	must(t, err)
	if len(pages[0]) != len(want) {
		t.Fatalf("page 2 has %d bytes, the reference %d", len(pages[0]), len(want))
	}
	off := 0 // a small tolerance, for a new Ghostscript or compiler version
	for i := range want {
		if d := int(want[i]) - int(pages[0][i]); d > 24 || d < -24 {
			off++
		}
	}
	if off*200 > len(want) {
		t.Errorf("page 2 differs from testdata/page2.ppm in %d of %d values", off, len(want))
	}
}
