"""Build a temporary instrumentation overlay for an isolated A08 service."""

import json
from pathlib import Path
import subprocess


ROOT = Path(__file__).resolve().parents[1]
PROFILE_ENV = "AEGIS_A08_PROFILE_FILE"

# The overlay adds a timer to three existing packages. Opening an existing
# report at entry prevents work begun outside a sample from entering that
# sample. Each record is a small, append-only write with no request data.
TIMER = r'''
func a08Measure(phase string) func(int64) {
	path := os.Getenv("AEGIS_A08_PROFILE_FILE")
	if path == "" {
		return func(int64) {}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return func(int64) {}
	}
	begin := time.Now()
	return func(size int64) {
		elapsed := time.Since(begin).Nanoseconds()
		_, _ = fmt.Fprintf(f, `{"phase":%q,"ns":%d,"bytes":%d}`+"\n", phase, elapsed, size)
		_ = f.Close()
	}
}
'''


def replace_once(text, original, replacement, name):
    if text.count(original) != 1:
        raise ValueError(f"A08 overlay anchor changed in {name}: {original!r}")
    return text.replace(original, replacement, 1)


def timer(phase, size=0):
    return f'\n\tdefer a08Measure("{phase}")({size})'


def build_probe(tmp):
    """Build the real cmd/aegis binary without editing the checkout's Go files."""
    tmp = Path(tmp).resolve()
    overlay_dir = tmp / "a08-overlay"
    overlay_dir.mkdir()
    sources = {}

    def load(name):
        if name not in sources:
            sources[name] = (ROOT / name).read_text(encoding="utf-8")
        return sources[name]

    def patch(name, original, replacement):
        sources[name] = replace_once(load(name), original, replacement, name)

    def after(name, anchor, addition):
        patch(name, anchor, anchor + addition)

    def import_timer(name):
        source = load(name)
        imports = "".join(f'\n\t"{module}"' for module in ("fmt", "os", "time")
                          if f'\n\t"{module}"' not in source)
        if imports:
            after(name, "import (", imports)
        sources[name] += TIMER

    grant = "internal/coreb/history_reuse.go"
    after(grant,
          "func readHistoryGrant(ctx context.Context, tx *sql.Tx, p, dest, id int64) (HistoryGrant, error) {",
          timer("grant_row"))
    after(grant,
          "func (s Store) resolveHistoryGrant(ctx context.Context, tx *sql.Tx, p, dest, id int64) (HistoryGrant, HistorySummary, error) {",
          timer("grant_resolve"))
    import_timer(grant)

    after("internal/coreb/history_dependencies.go",
          "func checkHistoryDependencies(ctx context.Context, tx *sql.Tx, ids string, args ...any) error {",
          timer("grant_dependencies"))
    after("internal/coreb/input.go",
          "func prepareMessages(ctx context.Context, tx *sql.Tx, p, conversation, userSeq int64, system, userData string, budget int, v2 bool, h historySelection, doc ...bool) ([]byte, string, error) {",
          timer("work_view"))
    after("internal/coreb/history_handoff.go", "\tvar data, raw, resultProfile string",
          '\n\tfinishA08 := a08Measure("ledger_refetch")')
    after("internal/coreb/history_handoff.go",
          "\t\tproject, source, parent.Invocation).Scan(&data, &raw, &sourceCount, &resultProfile)",
          "\n\tfinishA08(int64(len(data) + len(raw)))")

    resolver = "internal/contextmanager/fixed_v2_read.go"
    after(resolver,
          "func resolveTyped(ctx context.Context, tx *sql.Tx, p int64, s FixedSourceV2, blobs artifact.Store) (ResolvedFixedSource, error) {",
          timer("fixed_source_resolve"))
    import_timer(resolver)

    disk = "internal/artifact/disk_blob.go"
    after(disk,
          "func (b DiskBlobStore) ReadTo(ctx context.Context, key string, length int64, expected []byte, dst io.Writer) error {",
          timer("blob_read", "length"))
    verify = "\tn, err := io.CopyN(h, ctxReader{ctx: ctx, r: f}, length)"
    patch(disk, verify,
          '\tfinishA08Verify := a08Measure("blob_verify")\n' + verify
          + "\n\tdefer func() {\n\t\tif finishA08Verify != nil {\n"
          + "\t\t\tfinishA08Verify(n)\n\t\t}\n\t}()")
    seek = "\tif _, err = f.Seek(0, io.SeekStart); err != nil {"
    patch(disk, seek, "\tfinishA08Verify(n)\n\tfinishA08Verify = nil\n" + seek)
    deliver = "\tn, err = io.CopyN(dst, ctxReader{ctx: ctx, r: f}, length)"
    patch(disk, deliver,
          '\tfinishA08Delivery := a08Measure("blob_delivery")\n' + deliver + "\n\tfinishA08Delivery(n)")
    import_timer(disk)

    replacements = {}
    for name, source in sources.items():
        path = overlay_dir / Path(name).name
        path.write_text(source, encoding="utf-8", newline="\n")
        replacements[str(ROOT / name)] = str(path)
    manifest = overlay_dir / "overlay.json"
    manifest.write_text(json.dumps({"Replace": replacements}), encoding="utf-8")

    binary = tmp / "aegis-a08-probe"
    subprocess.run(["go", "build", "-overlay", str(manifest), "-o", str(binary), "./cmd/aegis"],
                   cwd=ROOT, check=True)
    return binary
