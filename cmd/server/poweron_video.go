package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

// poweron: o envio antigo (WAHA) convertia o vídeo para H.264/AAC leve e mandava a
// duração e a miniatura. Mandar o arquivo cru, só com a URL, chegava como um quadro
// cinza e com "erro no download". Aqui o vídeo sai no mesmo padrão de antes:
//   - H.264 yuv420p + AAC, com o índice (moov) no começo;
//   - acima de videoHeavy é recodificado, para baixar rápido no celular do cliente;
//   - com duração, largura, altura e miniatura;
//   - sem StreamingSidecar: o WhatsApp baixa inteiro antes de tocar.
// Se a preparação falhar, o vídeo segue como veio (nunca deixa de enviar por isso).

const (
	videoHeavy          = 8 << 20
	videoProbeTimeout   = 15 * time.Second
	videoRemuxTimeout   = 30 * time.Second
	videoConvertTimeout = 60 * time.Second
)

// Uma conversão por vez, para não tirar processador das ligações.
var videoConvertSlot = make(chan struct{}, 1)

type videoInfo struct {
	VCodec, PixFmt, ACodec string
	Width, Height, Seconds uint32
	Thumb                  []byte
}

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

// probeVideo lê codec, duração e tamanho (já contando a rotação do celular).
func probeVideo(ctx context.Context, path string) (videoInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, videoProbeTimeout)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-print_format", "json",
		"-show_streams", "-show_format", path).Output()
	if err != nil {
		return videoInfo{}, err
	}
	return parseVideoProbe(raw)
}

func parseVideoProbe(raw []byte) (videoInfo, error) {
	var p struct {
		Streams []struct {
			CodecType    string `json:"codec_type"`
			CodecName    string `json:"codec_name"`
			PixFmt       string `json:"pix_fmt"`
			Width        uint32 `json:"width"`
			Height       uint32 `json:"height"`
			SideDataList []struct {
				Rotation float64 `json:"rotation"`
			} `json:"side_data_list"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	var v videoInfo
	if err := json.Unmarshal(raw, &p); err != nil {
		return v, err
	}
	for _, s := range p.Streams {
		switch {
		case s.CodecType == "video" && v.VCodec == "":
			v.VCodec, v.PixFmt, v.Width, v.Height = s.CodecName, s.PixFmt, s.Width, s.Height
			for _, sd := range s.SideDataList {
				if int(math.Abs(math.Round(sd.Rotation)))%180 == 90 {
					v.Width, v.Height = v.Height, v.Width
				}
			}
		case s.CodecType == "audio" && v.ACodec == "":
			v.ACodec = s.CodecName
		}
	}
	if v.VCodec == "" {
		return v, errors.New("arquivo sem vídeo")
	}
	if d, err := strconv.ParseFloat(p.Format.Duration, 64); err == nil && d > 0 {
		v.Seconds = uint32(math.Max(1, math.Round(d)))
	}
	return v, nil
}

func (v videoInfo) needsConvert(size int) bool {
	return size > videoHeavy || v.VCodec != "h264" || v.PixFmt != "yuv420p" || (v.ACodec != "" && v.ACodec != "aac")
}

// rewriteVideo grava em out um MP4 com o índice no começo; convert recodifica.
func rewriteVideo(ctx context.Context, in, out string, convert bool) ([]byte, error) {
	args := []string{"-n", "10", "ffmpeg", "-nostdin", "-y", "-loglevel", "error", "-i", in,
		"-map", "0:v:0", "-map", "0:a:0?"}
	timeout := videoRemuxTimeout
	if convert {
		timeout = videoConvertTimeout
		args = append(args, "-threads", "2", "-c:v", "libx264", "-preset", "veryfast", "-crf", "25",
			"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "128k", "-ac", "2")
	} else {
		args = append(args, "-c", "copy")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if convert {
		select {
		case videoConvertSlot <- struct{}{}:
			defer func() { <-videoConvertSlot }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	args = append(args, "-movflags", "+faststart", out)
	if err := exec.CommandContext(ctx, "nice", args...).Run(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	if !mp4Streamable(data) {
		return nil, errors.New("vídeo sem índice no começo")
	}
	return data, nil
}

// videoThumb tira a miniatura JPEG (até 240 px) de um quadro do começo.
func videoThumb(ctx context.Context, path string, seconds uint32) []byte {
	ctx, cancel := context.WithTimeout(ctx, videoProbeTimeout)
	defer cancel()
	at := "0"
	if seconds > 2 {
		at = "1"
	}
	jpg, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-loglevel", "error", "-ss", at, "-i", path,
		"-frames:v", "1", "-vf", "scale=240:240:force_original_aspect_ratio=decrease", "-q:v", "8",
		"-f", "mjpeg", "pipe:1").Output()
	if err != nil || len(jpg) == 0 || len(jpg) > 40<<10 {
		return nil
	}
	return jpg
}

// prepareVideo devolve o vídeo pronto para o WhatsApp e os dados da mensagem.
func prepareVideo(ctx context.Context, data []byte) ([]byte, videoInfo) {
	dir, err := os.MkdirTemp("", "povid-*")
	if err != nil {
		return data, videoInfo{}
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "in")
	if err = os.WriteFile(path, data, 0o600); err != nil {
		return data, videoInfo{}
	}
	info, err := probeVideo(ctx, path)
	if err != nil {
		return data, videoInfo{}
	}
	done := false
	if info.needsConvert(len(data)) {
		out := filepath.Join(dir, "conv.mp4")
		if fixed, cerr := rewriteVideo(ctx, path, out, true); cerr == nil {
			// Vídeo já compatível só troca se ficou mais leve.
			if len(fixed) < len(data) || info.needsConvert(0) {
				data, path, done = fixed, out, true
			}
		}
	}
	if !done && !mp4Streamable(data) {
		out := filepath.Join(dir, "copy.mp4")
		if fixed, cerr := rewriteVideo(ctx, path, out, false); cerr == nil {
			data, path = fixed, out
		}
	}
	if final, perr := probeVideo(ctx, path); perr == nil {
		info = final
	}
	info.Thumb = videoThumb(ctx, path, info.Seconds)
	return data, info
}

// uploadVideo prepara o vídeo, sobe para o WhatsApp e monta a mensagem completa.
func (s *Session) uploadVideo(ctx context.Context, data []byte, mime, caption string) (*waE2E.VideoMessage, error) {
	ready, info := prepareVideo(ctx, data)
	if info.VCodec != "" || mime == "" {
		mime = "video/mp4"
	}
	up, err := s.client.Upload(ctx, ready, whatsmeow.MediaVideo)
	if err != nil {
		return nil, err
	}
	return newVideoMessage(up, info, mime, caption), nil
}

func newVideoMessage(up whatsmeow.UploadResponse, info videoInfo, mime, caption string) *waE2E.VideoMessage {
	vm := &waE2E.VideoMessage{
		Mimetype: proto.String(mime),
		URL:      &up.URL, DirectPath: &up.DirectPath, MediaKey: up.MediaKey,
		FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256, FileLength: proto.Uint64(up.FileLength),
		MediaKeyTimestamp: proto.Int64(time.Now().Unix()),
		JPEGThumbnail:     info.Thumb,
	}
	if caption != "" {
		vm.Caption = proto.String(caption)
	}
	if info.Seconds > 0 {
		vm.Seconds = proto.Uint32(info.Seconds)
	}
	if info.Width > 0 && info.Height > 0 {
		vm.Width, vm.Height = proto.Uint32(info.Width), proto.Uint32(info.Height)
	}
	return vm
}
