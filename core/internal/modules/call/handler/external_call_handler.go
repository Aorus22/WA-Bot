package handler

import (
	"errors"
	"net/http"
	"strings"
	"time"

	apikeymw "wa-bot/internal/modules/apikey/middleware"
	"wa-bot/internal/modules/call/model"
	"wa-bot/internal/modules/call/service"
	"wa-bot/internal/platform/httpx"
)

const maxExternalBodyBytes = 2 << 20
const multipartMaxBytes = 30 << 20

type externalCallMedia struct {
	Mode        string `json:"mode"`
	Text        string `json:"text"`
	Voice       string `json:"voice"`
	ReferenceID string `json:"reference_id"`
	AudioURL    string `json:"audio_url"`
}

type externalCallRequest struct {
	Target              string            `json:"target"`
	Type                model.CallType    `json:"type"`
	Media               externalCallMedia `json:"media"`
	HangupAfterPlayback bool              `json:"hangup_after_playback"`
	RingTimeoutSeconds  *int              `json:"ring_timeout_seconds,omitempty"`
}

type ExternalCallHandler struct {
	callSvc *service.CallService
	tts     service.TTSProvider
}

func NewExternalCallHandler(callSvc *service.CallService, tts service.TTSProvider) *ExternalCallHandler {
	return &ExternalCallHandler{callSvc: callSvc, tts: tts}
}

func (eh *ExternalCallHandler) CreateCall(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		eh.createCallMultipart(w, r)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxExternalBodyBytes)
	var req externalCallRequest
	if err := httpx.ReadJSON(r, &req); err != nil {
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
			"error": "invalid_request", "message": "invalid or too large request body",
		})
		return
	}
	if req.Target == "" {
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
			"error": "invalid_target", "message": "target is required",
		})
		return
	}
	callType := req.Type
	if callType == "" {
		callType = model.CallTypeAudio
	}
	if callType != model.CallTypeAudio {
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
			"error": "video_not_ready", "message": "only audio calls are supported",
		})
		return
	}

	mediaMode := model.MediaMode(req.Media.Mode)
	var audio *service.AudioResult
	switch mediaMode {
	case model.MediaModeTTS:
		if req.Media.Text == "" {
			httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
				"error": "invalid_media", "message": "tts media requires text",
			})
			return
		}
		if eh.tts == nil {
			httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
				"error": "tts_unavailable", "message": "tts provider is not configured",
			})
			return
		}
		res, err := eh.tts.Synthesize(r.Context(), service.TTSRequest{Text: req.Media.Text, Voice: req.Media.Voice, ReferenceID: req.Media.ReferenceID})
		if err != nil {
			httpx.WriteJSONStatus(w, http.StatusBadGateway, map[string]string{
				"error": "tts_failed", "message": "failed to synthesize speech",
			})
			return
		}
		audio = res
	case model.MediaModeAudioFile:
		if req.Media.AudioURL == "" {
			httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
				"error": "invalid_media", "message": "audio_file media requires audio_url",
			})
			return
		}
		res, err := service.PrepareAudioFile(r.Context(), req.Media.AudioURL)
		if err != nil {
			sendAudioError(w, err, "failed to fetch audio file")
			return
		}
		audio = res
	default:
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
			"error": "invalid_media", "message": "unsupported media mode",
		})
		return
	}

	var ringTimeout time.Duration
	if req.RingTimeoutSeconds != nil {
		ringTimeout = time.Duration(*req.RingTimeoutSeconds) * time.Second
	}

	state, err := eh.callSvc.StartExternalCall(r.Context(), service.ExternalCallRequest{
		Target:              req.Target,
		Type:                callType,
		MediaMode:           mediaMode,
		Audio:               audio,
		HangupAfterPlayback: req.HangupAfterPlayback,
		RingTimeout:         ringTimeout,
		APIKeyID:            apikeymw.APIKeyIDFromContext(r.Context()),
	})
	if err != nil {
		if audio != nil && audio.Cleanup != nil {
			audio.Cleanup()
		}
		writeExternalCallError(w, err)
		return
	}
	httpx.WriteJSONStatus(w, http.StatusAccepted, map[string]interface{}{
		"id":     state.ID,
		"status": "preparing",
	})
}

func (eh *ExternalCallHandler) createCallMultipart(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, multipartMaxBytes)
	if err := r.ParseMultipartForm(multipartMaxBytes); err != nil {
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
			"error": "invalid_multipart", "message": "failed to parse multipart form",
		})
		return
	}
	defer r.MultipartForm.RemoveAll()

	target := r.FormValue("target")
	if target == "" {
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
			"error": "invalid_target", "message": "target is required",
		})
		return
	}

	mediaMode := model.MediaMode(r.FormValue("media_mode"))
	if mediaMode == "" {
		mediaMode = model.MediaModeAudioFile
	}
	var audio *service.AudioResult
	switch mediaMode {
	case model.MediaModeAudioFile:
		data, _, err := httpx.ReadMultipartFile(r, "file")
		if err == nil {
			res, aerr := service.PrepareAudioMultipart(data)
			if aerr != nil {
				sendAudioError(w, aerr, "failed to process audio")
				return
			}
			audio = res
			break
		}
		audioURL := r.FormValue("audio_url")
		if audioURL == "" {
			httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
				"error": "invalid_media", "message": "audio_file media requires file upload or audio_url",
			})
			return
		}
		res, aerr := service.PrepareAudioFile(r.Context(), audioURL)
		if aerr != nil {
			sendAudioError(w, aerr, "failed to process audio")
			return
		}
		audio = res
	case model.MediaModeTTS:
		if eh.tts == nil {
			httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
				"error": "tts_unavailable", "message": "tts provider is not configured",
			})
			return
		}
		res, err := eh.tts.Synthesize(r.Context(), service.TTSRequest{
			Text:        r.FormValue("text"),
			Voice:       r.FormValue("voice"),
			ReferenceID: r.FormValue("reference_id"),
		})
		if err != nil {
			httpx.WriteJSONStatus(w, http.StatusBadGateway, map[string]string{
				"error": "tts_failed", "message": "failed to synthesize speech",
			})
			return
		}
		audio = res
	default:
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
			"error": "invalid_media", "message": "unsupported media mode",
		})
		return
	}

	callType := model.CallType(r.FormValue("type"))
	if callType == "" {
		callType = model.CallTypeAudio
	}
	if callType != model.CallTypeAudio {
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{
			"error": "video_not_ready", "message": "only audio calls are supported",
		})
		if audio != nil && audio.Cleanup != nil {
			audio.Cleanup()
		}
		return
	}
	state, err := eh.callSvc.StartExternalCall(r.Context(), service.ExternalCallRequest{
		Target:              target,
		Type:                callType,
		MediaMode:           mediaMode,
		Audio:               audio,
		HangupAfterPlayback: r.FormValue("hangup_after_playback") == "true",
		APIKeyID:            apikeymw.APIKeyIDFromContext(r.Context()),
	})
	if err != nil {
		if audio != nil && audio.Cleanup != nil {
			audio.Cleanup()
		}
		writeExternalCallError(w, err)
		return
	}
	httpx.WriteJSONStatus(w, http.StatusAccepted, map[string]interface{}{
		"id":     state.ID,
		"status": "preparing",
	})
}

func sendAudioError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, service.ErrUnsupportedAudio):
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "unsupported_audio", "message": "unsupported audio format"})
	case errors.Is(err, service.ErrBlockedAddress):
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "audio_download_failed", "message": "audio source address is blocked"})
	default:
		httpx.WriteJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "audio_download_failed", "message": fallback})
	}
}

func (eh *ExternalCallHandler) GetCallStatus(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	apiKeyID := apikeymw.APIKeyIDFromContext(r.Context())
	hasWrite := apikeymw.HasScopeFromContext(r.Context(), "calls:write")
	state, err := eh.callSvc.GetCallStatus(r.Context(), id, apiKeyID, hasWrite)
	if err != nil {
		writeExternalCallError(w, err)
		return
	}
	httpx.WriteJSON(w, state)
}

func (eh *ExternalCallHandler) HangupCall(w http.ResponseWriter, r *http.Request) {
	id := httpx.PathVar(r, "id")
	apiKeyID := apikeymw.APIKeyIDFromContext(r.Context())
	hasWrite := apikeymw.HasScopeFromContext(r.Context(), "calls:write")
	if err := eh.callSvc.HangupCall(r.Context(), id, apiKeyID, hasWrite); err != nil {
		writeExternalCallError(w, err)
		return
	}
	httpx.WriteJSON(w, map[string]string{"status": "ended"})
}

func writeExternalCallError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrCallAlreadyActive):
		httpx.WriteJSONStatus(w, http.StatusConflict, map[string]string{"error": "call_already_active", "message": "a call is already active"})
	case errors.Is(err, service.ErrCallNotFound), errors.Is(err, service.ErrCallNotOwned):
		httpx.WriteJSONStatus(w, http.StatusNotFound, map[string]string{"error": "call_not_found", "message": "call not found"})
	case errors.Is(err, service.ErrCallNotActive):
		httpx.WriteJSONStatus(w, http.StatusConflict, map[string]string{"error": "call_not_active", "message": "call is not active"})
	case errors.Is(err, service.ErrWhatsAppNotConnected):
		httpx.WriteJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "whatsapp_not_connected", "message": "whatsapp client is not connected"})
	case errors.Is(err, service.ErrInvalidTarget):
		httpx.WriteJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_target", "message": "invalid target"})
	case errors.Is(err, service.ErrNotImplemented), errors.Is(err, service.ErrGroupNotSupported):
		httpx.WriteJSONStatus(w, http.StatusNotImplemented, map[string]string{"error": "not_implemented", "message": "not implemented"})
	default:
		httpx.WriteJSONStatus(w, http.StatusInternalServerError, map[string]string{"error": "internal_error", "message": "internal error"})
	}
}
