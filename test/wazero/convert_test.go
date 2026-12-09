// Package wazero runs out/ghostscript.wasm in wazero, the runtime DeskSafe
// uses: PDF -> PDF/A-2b with exception handling enabled, one compiled module
// and a fresh instance per conversion (SPEC-pdfa PA-5).
//
// Run after build/build.sh:  cd test/wazero && go test -v ./...
package wazero

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"
)

var root = filepath.Join("..", "..")

// features: WebAssembly 2.0 plus exception handling, which Ghostscript's
// setjmp/longjmp is compiled to.
const features = api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling

type engine struct {
	rt       wazero.Runtime
	compiled wazero.CompiledModule
}

func newEngine(t testing.TB, f api.CoreFeatures) (*engine, error) {
	t.Helper()
	ctx := context.Background()
	wasm, err := os.ReadFile(filepath.Join(root, "out", "ghostscript.wasm"))
	if err != nil {
		t.Fatalf("build the module first (build/build.sh): %v", err)
	}
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithCoreFeatures(f).
		WithCloseOnContextDone(true))
	t.Cleanup(func() { rt.Close(ctx) })
	wasi_snapshot_preview1.MustInstantiate(ctx, rt)
	compiled, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		return nil, err
	}
	return &engine{rt: rt, compiled: compiled}, nil
}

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

// convert runs one PDF/A conversion in a fresh instance. The work directory
// is a real temp dir here; DeskSafe mounts an in-memory file system instead.
func (e *engine) convert(t testing.TB, ctx context.Context, input []byte) ([]byte, string, error) {
	t.Helper()
	work := t.TempDir()
	must(t, os.WriteFile(filepath.Join(work, "PDFA_def.ps"), pdfaDef(t), 0o600))
	must(t, os.WriteFile(filepath.Join(work, "in.pdf"), input, 0o600))

	var stderr bytes.Buffer
	cfg := wazero.NewModuleConfig().
		WithName(""). // allow several instances of the same module
		WithArgs("gs",
			"-dSAFER", "-dBATCH", "-dNOPAUSE", "-q",
			"-sDEVICE=pdfwrite", "-dPDFA=2", "-dPDFACompatibilityPolicy=1",
			"-sColorConversionStrategy=RGB",
			// No object streams: veraPDF rejects pdfwrite's object streams
			// under rule 6.1.7.1-1; the flat output passes.
			"-dWriteObjStms=false", "-dWriteXRefStm=false",
			"--permit-file-read=/work/",
			"-sOutputFile=/work/out.pdf",
			"/work/PDFA_def.ps", "/work/in.pdf").
		WithEnv("TMPDIR", "/work").
		WithStderr(&stderr).
		WithFSConfig(wazero.NewFSConfig().WithDirMount(work, "/work"))

	mod, err := e.rt.InstantiateModule(ctx, e.compiled, cfg)
	if mod != nil {
		mod.Close(ctx)
	}
	var exit *sys.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 0 {
		err = nil
	}
	if err != nil {
		return nil, stderr.String(), err
	}
	out, err := os.ReadFile(filepath.Join(work, "out.pdf"))
	return out, stderr.String(), err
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

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
