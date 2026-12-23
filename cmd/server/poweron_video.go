package main

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"go.mau.fi/whatsmeow"
)

// poweron: com o StreamingSidecar na mensagem, o WhatsApp de quem recebe tenta tocar
// o vídeo enquanto baixa. Isso só funciona se o índice do MP4 (moov) vier ANTES dos
// dados (mdat). Vídeo exportado com o índice no fim chegava com "erro no download".
// Aqui o índice vai para o começo (sem recodificar, sem perder qualidade); se não der,
// o vídeo segue como está e SEM o sidecar, e o WhatsApp baixa inteiro antes de tocar.

const videoRemuxTimeout = 60 * time.Second

// mp4Streamable diz se o moov vem antes do mdat.
func mp4Streamable(data []byte) bool {
	for off := uint64(0); off+8 <= uint64(len(data)); {
		size := uint64(binary.BigEndian.Uint32(data[off:]))
		switch string(data[off+4 : off+8]) {
		case "moov":
			return true
		case "mdat":
			return false
		}
		header := uint64(8)
		if size == 1 { // tamanho de 64 bits
			if off+16 > uint64(len(data)) {
				return false
			}
			size = binary.BigEndian.Uint64(data[off+8:])
			header = 16
		}
		if size < header || size > uint64(len(data))-off {
			return false
		}
		off += size
	}
	return false
}

// remuxFaststart move o moov para o começo, copiando vídeo e áudio como estão.
func remuxFaststart(ctx context.Context, data []byte) ([]byte, error) {
	dir, err := os.MkdirTemp("", "povid-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out.mp4")
	if err = os.WriteFile(in, data, 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, videoRemuxTimeout)
	defer cancel()
	if err = exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-y", "-loglevel", "error", "-i", in,
		"-map", "0:v:0", "-map", "0:a:0?", "-c", "copy", "-movflags", "+faststart", out).Run(); err != nil {
		return nil, err
	}
	fixed, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	if !mp4Streamable(fixed) {
		return nil, errors.New("vídeo sem índice no começo depois do remux")
	}
	return fixed, nil
}

// uploadVideo prepara o vídeo e sobe para o WhatsApp.
func (s *Session) uploadVideo(ctx context.Context, data []byte) (whatsmeow.UploadResponse, error) {
	streamable := mp4Streamable(data)
	if !streamable {
		if fixed, err := remuxFaststart(ctx, data); err == nil {
			data, streamable = fixed, true
		}
	}
	up, err := s.client.Upload(ctx, data, whatsmeow.MediaVideo)
	if !streamable {
		up.StreamingSidecar = nil
	}
	return up, err
}
