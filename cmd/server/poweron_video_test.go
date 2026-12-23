package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"go.mau.fi/whatsmeow"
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

func TestParseVideoProbe(t *testing.T) {
	v, err := parseVideoProbe([]byte(`{"streams":[{"codec_type":"audio","codec_name":"aac"},
		{"codec_type":"video","codec_name":"h264","pix_fmt":"yuv420p","width":1920,"height":1080,
		"side_data_list":[{"rotation":-90}]}],"format":{"duration":"58.334"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if v.Width != 1080 || v.Height != 1920 || v.Seconds != 58 {
		t.Errorf("dados errados: %+v", v)
	}
	if v.needsConvert(3 << 20) {
		t.Error("H.264/AAC leve não precisa converter")
	}
	if !v.needsConvert(24 << 20) {
		t.Error("vídeo pesado precisa converter")
	}
	v.VCodec = "hevc"
	if !v.needsConvert(1) {
		t.Error("HEVC precisa converter")
	}
	if _, err = parseVideoProbe([]byte(`{"streams":[{"codec_type":"audio"}]}`)); err == nil {
		t.Error("arquivo sem vídeo deveria dar erro")
	}
}

func TestNewVideoMessage(t *testing.T) {
	up := whatsmeow.UploadResponse{URL: "u", DirectPath: "d", FileLength: 9, StreamingSidecar: []byte("x")}
	vm := newVideoMessage(up, videoInfo{Seconds: 5, Width: 4, Height: 3, Thumb: []byte("j")}, "video/mp4", "")
	if vm.GetSeconds() != 5 || vm.GetWidth() != 4 || vm.GetHeight() != 3 || len(vm.JPEGThumbnail) == 0 {
		t.Error("faltou duração, tamanho ou miniatura")
	}
	if vm.StreamingSidecar != nil || vm.Caption != nil {
		t.Error("não deveria ter sidecar nem legenda vazia")
	}
}

func TestPrepareVideo(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe", "nice"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip("sem " + bin)
		}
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
	ready, info := prepareVideo(context.Background(), data)
	if !mp4Streamable(ready) || info.VCodec != "h264" || info.PixFmt != "yuv420p" || info.Seconds != 1 ||
		info.Width != 160 || info.Height != 120 || len(info.Thumb) == 0 {
		t.Errorf("vídeo não ficou no padrão: %+v", info)
	}
	junk := []byte("lixo")
	if out, bad := prepareVideo(context.Background(), junk); string(out) != "lixo" || bad.VCodec != "" {
		t.Error("arquivo ruim deveria seguir como veio")
	}
}
