package main

import (
	"net/http"
	"time"
)

// poweron: eventos de ligacao no webhook da sessao + consulta do estado de uma
// ligacao. A Power On usa isso para o card da ligacao no chat.

// poweronCallEvent manda {callId, direction, status, peer, startedAt, endedAt,
// endReason, durationMs} para o webhook da sessao como evento "call".
func (b *Broker) poweronCallEvent(r CallRecord, reason string) {
	fn := b.CallEventFn
	if fn == nil || r.SessionID == "" {
		return
	}
	d := map[string]any{
		"callId": r.CallID, "direction": r.Direction, "status": string(r.Status),
		"peer": r.Peer, "startedAt": r.StartedAt, "at": time.Now().UnixMilli(),
	}
	if r.EndedAt != nil {
		d["endedAt"] = *r.EndedAt
		d["durationMs"] = *r.EndedAt - r.StartedAt
	}
	if reason != "" {
		d["endReason"] = reason
	} else if r.EndReason != "" {
		d["endReason"] = r.EndReason
	}
	go fn(r.SessionID, d)
}

// GET /api/sessions/{sid}/calls/{id}/state -> estado atual (ou o final, do historico)
func (s *server) handlePoweronCallState(w http.ResponseWriter, r *http.Request) {
	sid, id := r.PathValue("sid"), r.PathValue("id")
	if c, ok := s.broker.getCall(id); ok && c.SessionID == sid {
		writeJSON(w, http.StatusOK, map[string]any{"call": c})
		return
	}
	for _, c := range s.broker.historyRows(sid, 500) {
		if c.CallID == id {
			writeJSON(w, http.StatusOK, map[string]any{"call": c})
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such call"})
}
