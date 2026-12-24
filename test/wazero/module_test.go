package wazero

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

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

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// render renders pages first to last of a PDF as PPM files, as DeskSafe does
// for previews (SPEC-preview PD-2).
func (e *engine) render(t testing.TB, ctx context.Context, input []byte, first, last, res string) ([][]byte, error) {
	t.Helper()
	work := t.TempDir()
	must(t, os.WriteFile(filepath.Join(work, "in.pdf"), input, 0o600))
	var stderr bytes.Buffer
	mod, err := e.rt.InstantiateModule(ctx, e.compiled, wazero.NewModuleConfig().
		WithName("").
		WithArgs("gs", "-dSAFER", "-dBATCH", "-dNOPAUSE", "-dQUIET", "-sDEVICE=ppmraw",
			"-dFirstPage="+first, "-dLastPage="+last, "-r"+res, "-dTextAlphaBits=4", "-dGraphicsAlphaBits=4",
			"--permit-file-read=/work/", "-sOutputFile=/work/p%04d.ppm", "/work/in.pdf").
		WithEnv("TMPDIR", "/work").
		WithStderr(&stderr).
		WithFSConfig(wazero.NewFSConfig().WithDirMount(work, "/work")))
	if mod != nil {
		mod.Close(ctx)
	}
	var exit *sys.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 0 {
		err = nil
	}
	if err != nil {
		t.Log(stderr.String())
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(work, "p*.ppm"))
	var out [][]byte
	for _, f := range files {
		b, err := os.ReadFile(f)
		must(t, err)
		out = append(out, b)
	}
	return out, err
}
