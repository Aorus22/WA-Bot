package handler

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"

	"wa-bot/internal/modules/call/service"
)

var mediaUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

type mediaControlMessage struct {
	Type string `json:"type"`
}

type CallMediaHandler struct {
	callSvc *service.CallService
}

func NewCallMediaHandler(callSvc *service.CallService) *CallMediaHandler {
	return &CallMediaHandler{callSvc: callSvc}
}

func (h *CallMediaHandler) ServeWS(w http.ResponseWriter, r *http.Request) {
	callID := mux.Vars(r)["id"]
	token := r.URL.Query().Get("token")

	if err := h.callSvc.ValidateMediaSession(callID, token); err != nil {
		switch err {
		case service.ErrMediaSessionExpired:
			writeMediaError(w, http.StatusUnauthorized, "media session expired")
		default:
			writeMediaError(w, http.StatusForbidden, "invalid media session")
		}
		return
	}

	media := h.callSvc.MediaForCall(callID)
	if media == nil {
		writeMediaError(w, http.StatusConflict, "call not active")
		return
	}

	conn, err := mediaUpgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("media ws upgrade error: %v", err)
		return
	}
	defer conn.Close()

	var writeMu sync.Mutex
	write := func(msgType int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(nowPlus(10))
		return conn.WriteMessage(msgType, data)
	}

	go h.readPump(conn, media)
	h.writePump(media, write)
}

func (h *CallMediaHandler) readPump(conn *websocket.Conn, media *service.CallMedia) {
	defer conn.Close()
	conn.SetReadLimit(1 << 20)
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(nowPlus(60))
		return nil
	})
	for {
		_ = conn.SetReadDeadline(nowPlus(60))
		_, data, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("media ws read error: %v", err)
			}
			return
		}
		kind, _, payload, err := service.ParseFrame(data)
		if err != nil {
			continue
		}
		switch kind {
		case service.FrameKindOutgoingAudio:
			frame, err := service.PCMS16ToFloat32(payload, 2)
			if err != nil {
				continue
			}
			media.WriteOutgoingAudio(frame)
		case service.FrameKindOutgoingVideo:
			_ = media.WriteOutgoingVideo(payload)
		}
	}
}

func (h *CallMediaHandler) writePump(media *service.CallMedia, write func(int, []byte) error) {
	audioCh := media.IncomingAudio()
	videoCh := media.IncomingVideo()
	keyframeCh := media.KeyframeRequests()
	endedCh := media.Ended()

	pingTicker := time.NewTicker(54 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case frame, ok := <-audioCh:
			if !ok {
				return
			}
			data, err := service.EncodeFrame(service.FrameKindIncomingAudio, nil, service.PCMFloat32ToS16(frame, 2))
			if err != nil {
				log.Printf("media ws encode audio frame: %v", err)
				continue
			}
			if err := write(websocket.BinaryMessage, data); err != nil {
				return
			}
		case vf, ok := <-videoCh:
			if !ok {
				return
			}
			meta, _ := json.Marshal(map[string]string{"participant_jid": vf.ParticipantJID})
			data, err := service.EncodeFrame(service.FrameKindIncomingVideo, meta, vf.AccessUnit)
			if err != nil {
				log.Printf("media ws encode video frame: %v", err)
				continue
			}
			if err := write(websocket.BinaryMessage, data); err != nil {
				return
			}
		case _, ok := <-keyframeCh:
			if !ok {
				return
			}
			body, _ := json.Marshal(mediaControlMessage{Type: "keyframe_request"})
			data, err := service.EncodeFrame(service.FrameKindKeyframe, nil, body)
			if err != nil {
				log.Printf("media ws encode keyframe frame: %v", err)
				continue
			}
			if err := write(websocket.BinaryMessage, data); err != nil {
				return
			}
		case <-pingTicker.C:
			if err := write(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-endedCh:
			_ = write(websocket.CloseMessage, []byte{})
			return
		}
	}
}

func writeMediaError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func nowPlus(seconds int64) time.Time {
	return time.Now().Add(time.Duration(seconds) * time.Second)
}
