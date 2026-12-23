package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestMP4Streamable(t *testing.T) {
	box := func(name string, body int) []byte {
		n := 8 + body
		return append([]byte{0, 0, byte(n >> 8), byte(n), name[0], name[1], name[2], name[3]}, make([]byte, body)...)
	}
	join := func(parts ...[]byte) (out []byte) {
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	if !mp4Streamable(join(box("ftyp", 24), box("moov", 100), box("mdat", 300))) {
		t.Error("moov no começo deveria ser streamable")
	}
	for name, data := range map[string][]byte{
		"moov no fim": join(box("ftyp", 24), box("free", 0), box("mdat", 300), box("moov", 100)),
		"vazio":       nil,
		"lixo":        []byte("isto não é um vídeo mp4"),
		"cortado":     box("ftyp", 24)[:20],
	} {
		if mp4Streamable(data) {
			t.Errorf("%s: não deveria ser streamable", name)
		}
	}
}

func TestRemuxFaststart(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("sem ffmpeg")
	}
	src := filepath.Join(t.TempDir(), "src.mp4")
	if out, err := exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=d=1:s=160x120",
		"-f", "lavfi", "-i", "sine=d=1", "-c:v", "mpeg4", "-c:a", "aac", src).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg não gerou o vídeo de teste: %v %s", err, out)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if mp4Streamable(data) {
		t.Fatal("o vídeo de teste deveria ter o moov no fim")
	}
	fixed, err := remuxFaststart(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	if !mp4Streamable(fixed) {
		t.Error("moov deveria ter ido para o começo")
	}
	if _, err = remuxFaststart(context.Background(), []byte("lixo")); err == nil {
		t.Error("lixo deveria dar erro (e o envio seguir sem sidecar)")
	}
}
