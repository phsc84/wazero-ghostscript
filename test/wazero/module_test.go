package wazero

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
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

// module is the compiled module and its runtime.
type module struct {
	rt       wazero.Runtime
	compiled wazero.CompiledModule
}

// compile is shared by all tests: like DeskSafe, they compile the module
// once and run every conversion in a fresh instance.
var compile = sync.OnceValues(func() (*module, error) { return compileWith(features) })

func compileWith(f api.CoreFeatures) (*module, error) {
	ctx := context.Background()
	wasm, err := os.ReadFile(filepath.Join(root, "out", "ghostscript.wasm"))
	if err != nil {
		return nil, fmt.Errorf("build the module first (build/build.sh): %w", err)
	}
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithCoreFeatures(f).
		WithCloseOnContextDone(true))
	wasi_snapshot_preview1.MustInstantiate(ctx, rt)
	compiled, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		rt.Close(ctx)
		return nil, err
	}
	return &module{rt, compiled}, nil
}

func load(t testing.TB) *module {
	t.Helper()
	m, err := compile()
	must(t, err)
	return m
}

// run runs Ghostscript in a fresh instance on in.pdf in the folder work,
// which it sees as /work. The error contains what Ghostscript wrote to
// stderr.
func (m *module) run(ctx context.Context, work string, args ...string) error {
	var stderr bytes.Buffer
	args = append([]string{"gs", "-dSAFER", "-dBATCH", "-dNOPAUSE", "--permit-file-read=/work/"}, args...)
	mod, err := m.rt.InstantiateModule(ctx, m.compiled, wazero.NewModuleConfig().
		WithName(""). // allow several instances of the same module
		WithArgs(append(args, "/work/in.pdf")...).
		WithEnv("TMPDIR", "/work").
		WithStderr(&stderr).
		WithFSConfig(wazero.NewFSConfig().WithDirMount(work, "/work")))
	if mod != nil {
		mod.Close(ctx)
	}
	var exit *sys.ExitError
	if err == nil || errors.As(err, &exit) && exit.ExitCode() == 0 {
		return nil
	}
	return fmt.Errorf("%w\n%s", err, stderr.String())
}

// convert converts a PDF to PDF/A-2b (SPEC-pdfa PA-5).
func (m *module) convert(t testing.TB, ctx context.Context, input []byte) ([]byte, error) {
	t.Helper()
	work := t.TempDir()
	must(t, os.WriteFile(filepath.Join(work, "PDFA_def.ps"), pdfaDef(t), 0o600))
	must(t, os.WriteFile(filepath.Join(work, "in.pdf"), input, 0o600))
	err := m.run(ctx, work, "-q",
		"-sDEVICE=pdfwrite", "-dPDFA=2", "-dPDFACompatibilityPolicy=1",
		"-sColorConversionStrategy=RGB",
		// No object streams: veraPDF rejects pdfwrite's object streams
		// under rule 6.1.7.1-1; the flat output passes.
		"-dWriteObjStms=false", "-dWriteXRefStm=false",
		"-sOutputFile=/work/out.pdf", "/work/PDFA_def.ps")
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(work, "out.pdf"))
}

// render renders pages first to last of a PDF as PPM files, as DeskSafe does
// for previews (SPEC-preview PD-2).
func (m *module) render(t testing.TB, ctx context.Context, input []byte, first, last, res string) ([][]byte, error) {
	t.Helper()
	work := t.TempDir()
	must(t, os.WriteFile(filepath.Join(work, "in.pdf"), input, 0o600))
	err := m.run(ctx, work, "-dQUIET",
		"-sDEVICE=ppmraw", "-dFirstPage="+first, "-dLastPage="+last, "-r"+res,
		"-dTextAlphaBits=4", "-dGraphicsAlphaBits=4", "-sOutputFile=/work/p%04d.ppm")
	if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(work, "p*.ppm"))
	must(t, err)
	var pages [][]byte
	for _, f := range files {
		pages = append(pages, readFile(t, f))
	}
	return pages, nil
}

func readFile(t testing.TB, elem ...string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(elem...))
	must(t, err)
	return b
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
