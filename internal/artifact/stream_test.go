package artifact

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var errInjectedWrite = errors.New("injected destination failure")

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errInjectedWrite }

type terminalReader struct {
	data     []byte
	terminal error
}

func TestDiskBlobPrepareCommitAndVerify(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte("blob-block-"), 9000)
	store := DiskBlobStore{Directory: dir}
	prepared, err := store.Prepare(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	obj := prepared.Object()
	if obj.ByteLength != int64(len(data)) || obj.Key != fmt.Sprintf("%x", sha256.Sum256(data)) {
		t.Fatalf("unexpected prepared metadata: %#v", obj)
	}
	if err = prepared.Commit(); err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	if err = store.ReadTo(context.Background(), obj.Key, obj.ByteLength, obj.SHA256, &got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), data) {
		t.Fatal("round trip differs")
	}
	if err = store.ReadTo(context.Background(), obj.Key, obj.ByteLength, obj.SHA256, failingWriter{}); !errors.Is(err, errInjectedWrite) {
		t.Fatalf("writer error was not propagated: %v", err)
	}
	object := filepath.Join(dir, obj.Key[:2], obj.Key+".blob")
	if err = os.WriteFile(object, append([]byte("!"), data[1:]...), 0600); err != nil {
		t.Fatal(err)
	}
	var damaged bytes.Buffer
	if err = store.ReadTo(context.Background(), obj.Key, obj.ByteLength, obj.SHA256, &damaged); !errors.Is(err, ErrIntegrity) || damaged.Len() != 0 {
		t.Fatalf("damaged object was written before verification: err=%v bytes=%d", err, damaged.Len())
	}
	if err = os.WriteFile(object, data, 0600); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".aegis-blob-tmp-") {
			t.Fatalf("temporary file remains: %s", entry.Name())
		}
	}
	tooLarge, prepErr := store.Prepare(context.Background(), bytes.NewReader(data), int64(len(data)-1))
	if prepErr == nil {
		tooLarge.Abort()
		t.Fatal("oversized object accepted")
	}
	if err = os.Remove(object); err != nil {
		t.Fatal(err)
	}
	err = store.ReadTo(context.Background(), obj.Key, obj.ByteLength, obj.SHA256, io.Discard)
	if !errors.Is(err, ErrIntegrity) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing object: %v", err)
	}
}

func (r *terminalReader) Read(p []byte) (int, error) {
	if len(r.data) > 0 {
		n := copy(p, r.data)
		r.data = r.data[n:]
		return n, nil
	}
	return 0, r.terminal
}

func TestReadChunkDistinguishesCleanEOFFromTruncation(t *testing.T) {
	buf := make([]byte, 8)
	clean := &terminalReader{data: []byte("end"), terminal: io.EOF}
	n, err := readChunk(clean, buf)
	if n != 3 || err != io.EOF || !bytes.Equal(buf[:n], []byte("end")) {
		t.Fatalf("clean EOF: n=%d err=%v data=%q", n, err, buf[:n])
	}
	broken := &terminalReader{data: []byte("cut"), terminal: io.ErrUnexpectedEOF}
	n, err = readChunk(broken, buf)
	if n != 3 || err != io.ErrUnexpectedEOF || !bytes.Equal(buf[:n], []byte("cut")) {
		t.Fatalf("truncated input: n=%d err=%v data=%q", n, err, buf[:n])
	}
}
