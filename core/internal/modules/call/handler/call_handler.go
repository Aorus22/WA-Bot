package handler

import (
	"errors"
	"net/http"
	"strconv"

	"wa-bot/internal/modules/call/model"
	"wa-bot/internal/modules/call/repository"
	"wa-bot/internal/modules/call/service"
	"wa-bot/internal/platform/httpx"
)

// PeerResolver resolves display names and canonical peer IDs for call history logs.
type PeerResolver interface {
	ResolveCallPeer(log *model.CallLog) (peerID, peerName string)
}

// CallHandler exposes the internal call REST API.
type CallHandler struct {
	callSvc *service.CallService
	peers   PeerResolver
}

func NewCallHandler(callSvc *service.CallService, peers PeerResolver) *CallHandler {
	return &CallHandler{callSvc: callSvc, peers: peers}
}

func (ch *CallHandler) SetPeerResolver(peers PeerResolver) {
	ch.peers = peers
}

func (ch *CallHandler) GetActiveCall(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, ch.callSvc.GetActiveCall())
}

func (ch *CallHandler) CreateCall(w http.ResponseWriter, r *http.Request) {
	var req model.CreateCallRequest
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	state, err := ch.callSvc.StartCall(r.Context(), req, model.CallSourceUI)
	if err != nil {
		writeCallError(w, err)
		return
	}
	httpx.WriteJSONStatus(w, http.StatusCreated, state)
}

func (ch *CallHandler) CreateGroupCall(w http.ResponseWriter, r *http.Request) {
	var req model.CreateGroupCallRequest
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	state, err := ch.callSvc.StartGroupCall(r.Context(), req, model.CallSourceUI)
	if err != nil {
		writeCallError(w, err)
		return
	}
	httpx.WriteJSONStatus(w, http.StatusCreated, state)
}

func (ch *CallHandler) AddCallParticipants(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	var req model.AddParticipantRequest
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(req.Targets) == 0 {
		httpx.WriteError(w, http.StatusBadRequest, "targets required")
		return
	}
	if errs := ch.callSvc.AddParticipants(r.Context(), id, req.Targets); len(errs) > 0 {
		writeCallError(w, errs[0])
		return
	}
	httpx.WriteJSON(w, map[string]string{"status": "participants_added"})
}

func (ch *CallHandler) RingCallParticipant(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	target := httpx.QueryParam(r, "target")
	if target == "" {
		httpx.WriteError(w, http.StatusBadRequest, "target required")
		return
	}
	if err := ch.callSvc.RingParticipant(r.Context(), id, target); err != nil {
		writeCallError(w, err)
		return
	}
	httpx.WriteJSON(w, map[string]string{"status": "ringing"})
}

func (ch *CallHandler) AnswerCall(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	if err := ch.callSvc.AnswerCall(r.Context(), id); err != nil {
		writeCallError(w, err)
		return
	}
	httpx.WriteJSON(w, map[string]string{"status": "answered"})
}

func (ch *CallHandler) RejectCall(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	if err := ch.callSvc.RejectCall(r.Context(), id); err != nil {
		writeCallError(w, err)
		return
	}
	httpx.WriteJSON(w, map[string]string{"status": "rejected"})
}

func (ch *CallHandler) HangupCall(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	if err := ch.callSvc.HangupCall(r.Context(), id, "", false); err != nil {
		writeCallError(w, err)
		return
	}
	httpx.WriteJSON(w, map[string]string{"status": "ended"})
}

func (ch *CallHandler) StartVideo(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	if err := ch.callSvc.StartVideo(r.Context(), id); err != nil {
		writeCallError(w, err)
		return
	}
	httpx.WriteJSON(w, map[string]string{"status": "video_started"})
}

func (ch *CallHandler) AcceptVideo(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	if err := ch.callSvc.AcceptVideo(r.Context(), id); err != nil {
		writeCallError(w, err)
		return
	}
	httpx.WriteJSON(w, map[string]string{"status": "video_accepted"})
}

func (ch *CallHandler) StopVideo(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	if err := ch.callSvc.StopVideo(r.Context(), id); err != nil {
		writeCallError(w, err)
		return
	}
	httpx.WriteJSON(w, map[string]string{"status": "video_stopped"})
}

func (ch *CallHandler) RejectVideo(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	if err := ch.callSvc.RejectVideo(r.Context(), id); err != nil {
		writeCallError(w, err)
		return
	}
	httpx.WriteJSON(w, map[string]string{"status": "video_rejected"})
}

func (ch *CallHandler) GetHistory(w http.ResponseWriter, r *http.Request) {
	filter := repository.HistoryFilter{}
	if limit, err := strconv.Atoi(httpx.QueryParam(r, "limit")); err == nil && limit > 0 {
		filter.Limit = limit
	}
	if before, err := strconv.ParseInt(httpx.QueryParam(r, "before"), 10, 64); err == nil {
		filter.Before = &before
	}
	filter.Direction = httpx.QueryParam(r, "direction")
	filter.Type = httpx.QueryParam(r, "type")
	filter.Status = httpx.QueryParam(r, "status")
	filter.Target = httpx.QueryParam(r, "target")

	logs, err := ch.callSvc.GetHistory(r.Context(), filter)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.WriteJSON(w, map[string]interface{}{
		"logs": ch.describeLogs(logs),
	})
}

type callLogView struct {
	model.CallLog
	PeerID   string `json:"peer_id"`
	PeerName string `json:"peer_name"`
}

func (ch *CallHandler) describeLogs(logs []*model.CallLog) []callLogView {
	out := make([]callLogView, 0, len(logs))
	for _, log := range logs {
		if log == nil {
			continue
		}
		view := callLogView{CallLog: *log}
		if ch.peers != nil {
			view.PeerID, view.PeerName = ch.peers.ResolveCallPeer(log)
		} else if log.GroupJID != "" {
			view.PeerID = log.GroupJID
		} else {
			view.PeerID = log.Target
		}
		out = append(out, view)
	}
	return out
}

func writeCallError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrCallAlreadyActive):
		httpx.WriteJSONStatus(w, http.StatusConflict, map[string]string{"error": "call_already_active", "message": "a call is already active"})
	case errors.Is(err, service.ErrCallNotFound):
		httpx.WriteJSONStatus(w, http.StatusNotFound, map[string]string{"error": "call_not_found", "message": "call not found"})
	case errors.Is(err, service.ErrCallNotActive):
		httpx.WriteJSONStatus(w, http.StatusConflict, map[string]string{"error": "call_not_active", "message": "call is not active"})
	case errors.Is(err, service.ErrWhatsAppNotConnected):
		httpx.WriteJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "whatsapp_not_connected", "message": "whatsapp client is not connected"})
	case errors.Is(err, service.ErrInvalidTarget):
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_target", "message": "invalid target"})
	case errors.Is(err, service.ErrCallNotOwned):
		httpx.WriteJSONStatus(w, http.StatusForbidden, map[string]string{"error": "call_not_owned", "message": "you do not own this call"})
	case errors.Is(err, service.ErrNotImplemented), errors.Is(err, service.ErrGroupNotSupported):
		httpx.WriteJSONStatus(w, http.StatusNotImplemented, map[string]string{"error": "not_implemented", "message": "not implemented"})
	default:
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
	}
}
