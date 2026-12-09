package main

// poweron: QR do pareamento em PNG, para quem nao escuta o SSE (ex.: Power On).
// GET /api/sessions/{sid}/qr.png  -> 200 image/png | 404 sem QR no momento.
// Use depois de POST /api/sessions/{sid}/pair; o QR muda a cada ~20 s.

import (
	"net/http"

	"rsc.io/qr"
)

func (s *server) handleSessionQRPNG(w http.ResponseWriter, r *http.Request) {
	txt := s.broker.LastQR(r.PathValue("sid"))
	if txt == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "sem QR no momento"})
		return
	}
	c, err := qr.Encode(txt, qr.M)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	c.Scale = 6
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(c.PNG())
}
