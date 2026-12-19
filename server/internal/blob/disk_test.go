package blob

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDiskWriteReadAndReplace(t *testing.T) {
	dir := t.TempDir()
	disk, err := NewDisk(dir)
	if err != nil {
		t.Fatal(err)
	}
	key := "AAAAAAAAAAAAAAAAAAAAAA/BBBBBBBBBBBBBBBBBBBBBB"
	first := []byte("first-cipher")
	n, _, err := disk.Write(key, 0, bytes.NewReader(first), 1024)
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len(first)) {
		t.Fatalf("wrote %d", n)
	}
	second := []byte("second-cipher-bytes")
	if _, _, err := disk.Write(key, 0, bytes.NewReader(second), 1024); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(key)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, second) {
		t.Fatalf("got %q", got)
	}
	size, err := disk.Size(key)
	if err != nil {
		t.Fatal(err)
	}
	if size != int64(len(second)) {
		t.Fatalf("size %d", size)
	}
}

func TestFreeBytes(t *testing.T) {
	free, err := FreeBytes(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if free == 0 {
		t.Fatal("expected free space")
	}
}
