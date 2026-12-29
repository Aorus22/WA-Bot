package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/mux"
	waTypes "go.mau.fi/whatsmeow/types"

	"wa-bot/internal/modules/chat/dto"
	chatrepo "wa-bot/internal/modules/chat/repository"
	whatsappInfra "wa-bot/internal/platform/whatsapp"
)

// MessageTypeHandler covers the phase-1 parity message types: polls,
// locations, contacts, and forwarding.
type MessageTypeHandler struct {
	handler *Handler
}

func NewMessageTypeHandler(h *Handler) *MessageTypeHandler {
	return &MessageTypeHandler{handler: h}
}

// saveSentRow stores and broadcasts an outgoing message with full metadata
// (extra/forwarded), which LogSentMessage cannot carry.
func (mth *MessageTypeHandler) saveSentRow(chatID, id, content, msgType string, extra *chatrepo.MessageExtra, forwarded bool) {
	mth.handler.SaveAndBroadcastMessage(&chatrepo.Message{
		ID:        id,
		ChatID:    chatID,
		From:      "me",
		To:        chatID,
		Content:   content,
		Timestamp: time.Now().Unix() * 1000,
		Status:    "sent",
		Type:      msgType,
		Extra:     extra,
		Forwarded: forwarded,
	})
}

func (mth *MessageTypeHandler) SendPoll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	chatID := mux.Vars(r)["chatId"]
	var req dto.SendPollRequest
	if err := mth.handler.readJSON(r, &req); err != nil {
		mth.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Secret != "" && !mth.handler.validateSecretValue(req.Secret) {
		mth.handler.sendError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	count := 1
	if req.MultiSelect {
		count = len(req.Options)
	}
	id, err := mth.handler.client.SendPoll(r.Context(), chatID, req.Question, req.Options, count)
	if err != nil {
		mth.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	options := make([]chatrepo.PollOption, len(req.Options))
	for i, o := range req.Options {
		options[i] = chatrepo.PollOption{Name: o}
	}
	mth.saveSentRow(chatID, id, "📊 "+req.Question, "poll", &chatrepo.MessageExtra{
		Poll: &chatrepo.PollMeta{
			Question:    req.Question,
			Options:     options,
			MultiSelect: req.MultiSelect,
			Votes:       map[string][]string{},
		},
	}, false)

	mth.handler.sendSuccess(w, map[string]interface{}{"id": id})
}

func (mth *MessageTypeHandler) SendButtons(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	chatID := mux.Vars(r)["chatId"]
	var req dto.SendButtonsRequest
	if err := mth.handler.readJSON(r, &req); err != nil {
		mth.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Secret != "" && !mth.handler.validateSecretValue(req.Secret) {
		mth.handler.sendError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	buttons := make([]whatsappInfra.QuickReplyButton, 0, len(req.Buttons))
	btnMeta := make([]chatrepo.InteractiveButtonMeta, 0, len(req.Buttons))
	for i, b := range req.Buttons {
		buttons = append(buttons, whatsappInfra.QuickReplyButton{
			ID:   b.ID,
			Text: b.Text,
		})
		id := strings.TrimSpace(b.ID)
		if id == "" {
			id = fmt.Sprintf("btn_%d", i+1)
		}
		btnMeta = append(btnMeta, chatrepo.InteractiveButtonMeta{
			Type: "quick_reply",
			ID:   id,
			Text: b.Text,
		})
	}

	id, err := mth.handler.client.SendButtons(r.Context(), chatID, req.Body, req.Footer, buttons, false)
	if err != nil {
		mth.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	mth.saveSentRow(chatID, id, req.Body, "interactive", &chatrepo.MessageExtra{
		Interactive: &chatrepo.InteractiveMeta{
			Kind:    "buttons",
			Body:    req.Body,
			Footer:  req.Footer,
			Buttons: btnMeta,
		},
	}, false)

	mth.handler.sendSuccess(w, map[string]interface{}{"id": id})
}

func (mth *MessageTypeHandler) SendCTAURL(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	chatID := mux.Vars(r)["chatId"]
	var req dto.SendCTAURLRequest
	if err := mth.handler.readJSON(r, &req); err != nil {
		mth.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Secret != "" && !mth.handler.validateSecretValue(req.Secret) {
		mth.handler.sendError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	id, err := mth.handler.client.SendCTAURL(r.Context(), chatID, req.Body, req.Footer, req.Text, req.URL, false)
	if err != nil {
		mth.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	mth.saveSentRow(chatID, id, req.Body, "interactive", &chatrepo.MessageExtra{
		Interactive: &chatrepo.InteractiveMeta{
			Kind:   "buttons",
			Body:   req.Body,
			Footer: req.Footer,
			Buttons: []chatrepo.InteractiveButtonMeta{{
				Type: "cta_url",
				Text: req.Text,
				URL:  req.URL,
			}},
		},
	}, false)

	mth.handler.sendSuccess(w, map[string]interface{}{"id": id})
}

func (mth *MessageTypeHandler) SendCTACopy(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	chatID := mux.Vars(r)["chatId"]
	var req dto.SendCTACopyRequest
	if err := mth.handler.readJSON(r, &req); err != nil {
		mth.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Secret != "" && !mth.handler.validateSecretValue(req.Secret) {
		mth.handler.sendError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	id, err := mth.handler.client.SendCTACopy(r.Context(), chatID, req.Body, req.Footer, req.Text, req.CopyCode, false)
	if err != nil {
		mth.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	mth.saveSentRow(chatID, id, req.Body, "interactive", &chatrepo.MessageExtra{
		Interactive: &chatrepo.InteractiveMeta{
			Kind:   "buttons",
			Body:   req.Body,
			Footer: req.Footer,
			Buttons: []chatrepo.InteractiveButtonMeta{{
				Type:     "cta_copy",
				Text:     req.Text,
				CopyCode: req.CopyCode,
			}},
		},
	}, false)

	mth.handler.sendSuccess(w, map[string]interface{}{"id": id})
}

func (mth *MessageTypeHandler) SendCTA(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	chatID := mux.Vars(r)["chatId"]
	var req dto.SendCTARequest
	if err := mth.handler.readJSON(r, &req); err != nil {
		mth.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Secret != "" && !mth.handler.validateSecretValue(req.Secret) {
		mth.handler.sendError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	buttons := make([]whatsappInfra.CTAButton, 0, len(req.Buttons))
	btnMeta := make([]chatrepo.InteractiveButtonMeta, 0, len(req.Buttons))
	for _, b := range req.Buttons {
		buttons = append(buttons, whatsappInfra.CTAButton{
			Type:     b.Type,
			Text:     b.Text,
			URL:      b.URL,
			CopyCode: b.CopyCode,
		})
		btnMeta = append(btnMeta, chatrepo.InteractiveButtonMeta{
			Type:     b.Type,
			Text:     b.Text,
			URL:      b.URL,
			CopyCode: b.CopyCode,
		})
	}

	id, err := mth.handler.client.SendCTA(r.Context(), chatID, req.Body, req.Footer, buttons, false)
	if err != nil {
		mth.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	mth.saveSentRow(chatID, id, req.Body, "interactive", &chatrepo.MessageExtra{
		Interactive: &chatrepo.InteractiveMeta{
			Kind:    "buttons",
			Body:    req.Body,
			Footer:  req.Footer,
			Buttons: btnMeta,
		},
	}, false)

	mth.handler.sendSuccess(w, map[string]interface{}{"id": id})
}

func (mth *MessageTypeHandler) SendList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	chatID := mux.Vars(r)["chatId"]
	var req dto.SendListRequest
	if err := mth.handler.readJSON(r, &req); err != nil {
		mth.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Secret != "" && !mth.handler.validateSecretValue(req.Secret) {
		mth.handler.sendError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	sectionsIn := make([]whatsappInfra.InteractiveSectionInput, 0, len(req.Sections))
	sectionsMeta := make([]chatrepo.InteractiveSectionMeta, 0, len(req.Sections))
	for si, s := range req.Sections {
		rowsIn := make([]whatsappInfra.InteractiveRowInput, 0, len(s.Rows))
		rowsMeta := make([]chatrepo.InteractiveRowMeta, 0, len(s.Rows))
		for ri, row := range s.Rows {
			id := strings.TrimSpace(row.ID)
			if id == "" {
				id = fmt.Sprintf("row_%d_%d", si+1, ri+1)
			}
			rowsIn = append(rowsIn, whatsappInfra.InteractiveRowInput{
				ID:          id,
				Title:       row.Title,
				Description: row.Description,
			})
			rowsMeta = append(rowsMeta, chatrepo.InteractiveRowMeta{
				ID:          id,
				Title:       row.Title,
				Description: row.Description,
			})
		}
		sectionsIn = append(sectionsIn, whatsappInfra.InteractiveSectionInput{
			Title: s.Title,
			Rows:  rowsIn,
		})
		sectionsMeta = append(sectionsMeta, chatrepo.InteractiveSectionMeta{
			Title: s.Title,
			Rows:  rowsMeta,
		})
	}

	id, err := mth.handler.client.SendList(r.Context(), chatID, req.Body, req.Footer, req.ButtonText, sectionsIn, false)
	if err != nil {
		mth.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	mth.saveSentRow(chatID, id, req.Body, "interactive", &chatrepo.MessageExtra{
		Interactive: &chatrepo.InteractiveMeta{
			Kind:   "list",
			Body:   req.Body,
			Footer: req.Footer,
			Buttons: []chatrepo.InteractiveButtonMeta{{
				Type:     "single_select",
				Text:     req.ButtonText,
				Sections: sectionsMeta,
			}},
		},
	}, false)

	mth.handler.sendSuccess(w, map[string]interface{}{"id": id})
}

func (mth *MessageTypeHandler) loadMediaBytes(ctx context.Context, mediaURL string) ([]byte, string, error) {
	u := strings.TrimSpace(mediaURL)
	if u == "" {
		return nil, "", fmt.Errorf("empty mediaUrl")
	}
	if strings.HasPrefix(u, "data:") {
		comma := strings.IndexByte(u, ',')
		if comma < 0 {
			return nil, "", fmt.Errorf("invalid data URI")
		}
		header := u[5:comma]
		payload := u[comma+1:]
		if !strings.Contains(header, ";base64") {
			return nil, "", fmt.Errorf("unsupported non-base64 data URI")
		}
		data, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, "", fmt.Errorf("decode data URI: %w", err)
		}
		mType := "image"
		if strings.HasPrefix(header, "video/") || strings.HasPrefix(http.DetectContentType(data), "video/") {
			mType = "video"
		}
		return data, mType, nil
	}
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		resp, err := http.Get(u) //nolint:gosec
		if err != nil {
			return nil, "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, "", fmt.Errorf("http %d fetching %s", resp.StatusCode, u)
		}
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, "", err
		}
		ct := resp.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "video/") {
			return data, "video", nil
		}
		return data, "image", nil
	}
	if mth.handler.storage == nil {
		return nil, "", fmt.Errorf("storage not configured")
	}
	key := strings.TrimPrefix(u, "/media/")
	rc, err := mth.handler.storage.Get(ctx, key)
	if err != nil {
		return nil, "", err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, "", err
	}
	mType := "image"
	ext := strings.ToLower(filepath.Ext(key))
	if ext == ".mp4" || ext == ".mov" || ext == ".webm" || strings.HasPrefix(http.DetectContentType(data), "video/") {
		mType = "video"
	}
	return data, mType, nil
}

func (mth *MessageTypeHandler) SendCarousel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	chatID := mux.Vars(r)["chatId"]
	var req dto.SendCarouselRequest
	if err := mth.handler.readJSON(r, &req); err != nil {
		mth.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Secret != "" && !mth.handler.validateSecretValue(req.Secret) {
		mth.handler.sendError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	cardsIn := make([]whatsappInfra.InteractiveCardInput, 0, len(req.Cards))
	cardsMeta := make([]chatrepo.InteractiveCardMeta, 0, len(req.Cards))
	for ci, c := range req.Cards {
		var mediaData []byte
		mType := strings.TrimSpace(c.MediaType)
		storedMediaURL := strings.TrimSpace(c.MediaURL)
		if storedMediaURL != "" {
			var detectedType string
			var err error
			mediaData, detectedType, err = mth.loadMediaBytes(r.Context(), storedMediaURL)
			if err != nil {
				mth.handler.sendError(w, http.StatusBadRequest, fmt.Sprintf("card %d media: %v", ci+1, err))
				return
			}
			if mType == "" {
				mType = detectedType
			}
			if strings.HasPrefix(storedMediaURL, "data:") && mth.handler.storage != nil {
				ext := ".jpg"
				if mType == "video" {
					ext = ".mp4"
				} else if exts, _ := mime.ExtensionsByType(http.DetectContentType(mediaData)); len(exts) > 0 {
					ext = exts[0]
				}
				key := fmt.Sprintf("carousel_%d_%d%s", time.Now().UnixNano(), ci+1, ext)
				if _, saveErr := mth.handler.storage.Save(r.Context(), key, bytes.NewReader(mediaData)); saveErr == nil {
					storedMediaURL = "/media/" + key
				} else {
					storedMediaURL = ""
				}
			}
		}

		btnsIn := make([]whatsappInfra.InteractiveCardButtonInput, 0, len(c.Buttons))
		btnsMeta := make([]chatrepo.InteractiveButtonMeta, 0, len(c.Buttons))
		for bi, b := range c.Buttons {
			bType := strings.TrimSpace(b.Type)
			if bType == "" {
				bType = "quick_reply"
			}
			id := strings.TrimSpace(b.ID)
			if bType == "quick_reply" && id == "" {
				id = fmt.Sprintf("card_%d_btn_%d", ci+1, bi+1)
			}
			btnsIn = append(btnsIn, whatsappInfra.InteractiveCardButtonInput{
				Type:     bType,
				ID:       id,
				Text:     b.Text,
				URL:      b.URL,
				CopyCode: b.CopyCode,
			})
			btnsMeta = append(btnsMeta, chatrepo.InteractiveButtonMeta{
				Type:     bType,
				ID:       id,
				Text:     b.Text,
				URL:      b.URL,
				CopyCode: b.CopyCode,
			})
		}

		cardsIn = append(cardsIn, whatsappInfra.InteractiveCardInput{
			Title:     c.Title,
			Body:      c.Body,
			Footer:    c.Footer,
			MediaType: mType,
			MediaData: mediaData,
			MediaURL:  storedMediaURL,
			Buttons:   btnsIn,
		})
		cardsMeta = append(cardsMeta, chatrepo.InteractiveCardMeta{
			HeaderMediaURL:  storedMediaURL,
			HeaderMediaType: mType,
			Title:           c.Title,
			Body:            c.Body,
			Footer:          c.Footer,
			Buttons:         btnsMeta,
		})
	}

	id, err := mth.handler.client.SendCarousel(r.Context(), chatID, req.Body, req.Footer, cardsIn, false)
	if err != nil {
		mth.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	mth.saveSentRow(chatID, id, req.Body, "interactive", &chatrepo.MessageExtra{
		Interactive: &chatrepo.InteractiveMeta{
			Kind:   "carousel",
			Body:   req.Body,
			Footer: req.Footer,
			Cards:  cardsMeta,
		},
	}, false)

	mth.handler.sendSuccess(w, map[string]interface{}{"id": id})
}

func (mth *MessageTypeHandler) SendAlbum(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	chatID := mux.Vars(r)["chatId"]
	var itemsIn []whatsappInfra.AlbumMediaInput
	var caption string
	var mentions []string

	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(128 << 20); err != nil {
			mth.handler.sendError(w, http.StatusBadRequest, err.Error())
			return
		}
		if secret := r.FormValue("secret"); secret != "" && !mth.handler.validateSecretValue(secret) {
			mth.handler.sendError(w, http.StatusUnauthorized, "Unauthorized")
			return
		}
		caption = r.FormValue("caption")
		mentions = ParseFormMentions(r)
		files := r.MultipartForm.File["files"]
		if len(files) == 0 {
			files = r.MultipartForm.File["file"]
		}
		if len(files) == 0 {
			mth.handler.sendError(w, http.StatusBadRequest, "no files provided")
			return
		}
		safeJID := strings.NewReplacer("@", "_", ".", "_").Replace(chatID)
		for i, fh := range files {
			f, err := fh.Open()
			if err != nil {
				mth.handler.sendError(w, http.StatusBadRequest, err.Error())
				return
			}
			data, err := io.ReadAll(f)
			_ = f.Close()
			if err != nil {
				mth.handler.sendError(w, http.StatusBadRequest, err.Error())
				return
			}
			ext := strings.ToLower(filepath.Ext(fh.Filename))
			mType := "image"
			if ext == ".mp4" || ext == ".mov" || ext == ".webm" || strings.HasPrefix(http.DetectContentType(data), "video/") {
				mType = "video"
				if ext == "" {
					ext = ".mp4"
				}
			} else if ext == "" {
				ext = ".jpg"
			}
			filename := fmt.Sprintf("album_sent_%d_%d_%s%s", time.Now().UnixMilli(), i, safeJID, ext)
			mediaURL := ""
			if mth.handler.storage != nil {
				if _, sErr := mth.handler.storage.Save(r.Context(), filename, bytes.NewReader(data)); sErr == nil {
					mediaURL = "/media/" + filename
				}
			}
			itemsIn = append(itemsIn, whatsappInfra.AlbumMediaInput{
				MediaType: mType,
				Data:      data,
				MediaURL:  mediaURL,
			})
		}
	} else {
		var req dto.SendAlbumRequest
		if err := mth.handler.readJSON(r, &req); err != nil {
			mth.handler.sendError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.Secret != "" && !mth.handler.validateSecretValue(req.Secret) {
			mth.handler.sendError(w, http.StatusUnauthorized, "Unauthorized")
			return
		}
		caption = req.Caption
		mentions = req.Mentions
		for i, it := range req.Items {
			data, detectedType, err := mth.loadMediaBytes(r.Context(), it.MediaURL)
			if err != nil {
				mth.handler.sendError(w, http.StatusBadRequest, fmt.Sprintf("item %d: %v", i+1, err))
				return
			}
			mType := strings.TrimSpace(it.MediaType)
			if mType == "" {
				mType = detectedType
			}
			itemsIn = append(itemsIn, whatsappInfra.AlbumMediaInput{
				MediaType: mType,
				Data:      data,
				MediaURL:  it.MediaURL,
				Caption:   it.Caption,
			})
		}
	}

	id, results, err := mth.handler.client.SendAlbumWithMentions(r.Context(), chatID, itemsIn, caption, false, mentions)
	if err != nil {
		mth.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if len(results) == 1 {
		r0 := results[0]
		var extra *chatrepo.MessageExtra
		if len(mentions) > 0 {
			extra = &chatrepo.MessageExtra{Mentions: append([]string(nil), mentions...)}
		}
		mth.saveSentRow(chatID, id, r0.Caption, r0.MediaType, extra, false)
	} else {
		albumItems := make([]chatrepo.AlbumItemMeta, 0, len(results))
		for _, res := range results {
			albumItems = append(albumItems, chatrepo.AlbumItemMeta{
				MsgID:     res.MsgID,
				MediaURL:  res.MediaURL,
				MediaType: res.MediaType,
				Caption:   res.Caption,
			})
		}
		content := caption
		if content == "" {
			content = "[Album]"
		}
		extra := &chatrepo.MessageExtra{
			Album: &chatrepo.AlbumMeta{Items: albumItems},
		}
		if len(mentions) > 0 {
			extra.Mentions = append([]string(nil), mentions...)
		}
		mth.saveSentRow(chatID, id, content, "album", extra, false)
	}

	mth.handler.sendSuccess(w, map[string]interface{}{"id": id})
}

func (mth *MessageTypeHandler) SendPollVote(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	vars := mux.Vars(r)
	chatID := vars["chatId"]
	msgID := vars["id"]

	var req dto.PollVoteRequest
	if err := mth.handler.readJSON(r, &req); err != nil {
		mth.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	if mth.handler.msgRepo == nil {
		mth.handler.sendError(w, http.StatusInternalServerError, "Message repository not configured")
		return
	}

	stored, err := mth.handler.msgRepo.GetMessageByID(msgID)
	if err != nil || stored.Extra == nil || stored.Extra.Poll == nil {
		mth.handler.sendError(w, http.StatusNotFound, "poll message not found")
		return
	}

	chatJID, err := waTypes.ParseJID(chatID)
	if err != nil {
		mth.handler.sendError(w, http.StatusBadRequest, "invalid chat JID")
		return
	}
	pollInfo := waTypes.MessageInfo{
		ID: msgID,
		MessageSource: waTypes.MessageSource{
			Chat:     chatJID,
			IsGroup:  strings.HasSuffix(chatID, "@g.us"),
			IsFromMe: stored.From == "me",
		},
	}
	if !pollInfo.IsFromMe && stored.From != "" {
		if sender, serr := waTypes.ParseJID(stored.From); serr == nil {
			pollInfo.Sender = sender
		}
	}

	if err := mth.handler.client.SendPollVote(r.Context(), pollInfo, req.Options); err != nil {
		mth.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Apply our own vote locally; the encrypted vote echo does not come back
	// to the sending device.
	if stored.Extra.Poll.Votes == nil {
		stored.Extra.Poll.Votes = map[string][]string{}
	}
	if len(req.Options) == 0 {
		delete(stored.Extra.Poll.Votes, "me")
	} else {
		stored.Extra.Poll.Votes["me"] = req.Options
	}
	if err := mth.handler.msgRepo.UpdateMessageExtra(msgID, stored.Extra); err == nil {
		mth.handler.BroadcastMessage("poll_update", map[string]interface{}{
			"chatId": chatID,
			"id":     msgID,
			"extra":  stored.Extra,
		})
	}

	mth.handler.sendSuccess(w, nil)
}

func (mth *MessageTypeHandler) SendLocation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	chatID := mux.Vars(r)["chatId"]
	var req dto.SendLocationRequest
	if err := mth.handler.readJSON(r, &req); err != nil {
		mth.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Secret != "" && !mth.handler.validateSecretValue(req.Secret) {
		mth.handler.sendError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var id string
	var err error
	if req.Live {
		id, err = mth.handler.client.SendLiveLocation(r.Context(), chatID, req.Latitude, req.Longitude, req.Caption, 1)
	} else {
		id, err = mth.handler.client.SendLocation(r.Context(), chatID, req.Latitude, req.Longitude, req.Name, req.Address)
	}
	if err != nil {
		mth.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	content := strings.TrimSpace(req.Name + " " + req.Address)
	if content == "" {
		if req.Live {
			content = "[Lokasi Langsung]"
		} else {
			content = "[Lokasi]"
		}
	}
	mth.saveSentRow(chatID, id, content, "location", &chatrepo.MessageExtra{
		Location: &chatrepo.LocationMeta{
			Latitude:  req.Latitude,
			Longitude: req.Longitude,
			Name:      req.Name,
			Address:   req.Address,
			Live:      req.Live,
		},
	}, false)

	mth.handler.sendSuccess(w, map[string]interface{}{"id": id})
}

func (mth *MessageTypeHandler) SendContact(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	chatID := mux.Vars(r)["chatId"]
	var req dto.SendContactRequest
	if err := mth.handler.readJSON(r, &req); err != nil {
		mth.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Secret != "" && !mth.handler.validateSecretValue(req.Secret) {
		mth.handler.sendError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var id string
	var err error
	var extra chatrepo.MessageExtra

	if len(req.Contacts) > 1 {
		pairs := make([]whatsappInfra.ContactPair, 0, len(req.Contacts))
		entries := make([]chatrepo.ContactEntry, 0, len(req.Contacts))
		display := req.DisplayName
		for _, c := range req.Contacts {
			pairs = append(pairs, whatsappInfra.ContactPair{DisplayName: c.DisplayName, Phone: c.Phone, VCard: c.VCard})
			entries = append(entries, chatrepo.ContactEntry{DisplayName: c.DisplayName, VCard: c.VCard})
		}
		if display == "" {
			display = req.Contacts[0].DisplayName
		}
		id, err = mth.handler.client.SendContacts(r.Context(), chatID, display, pairs)
		extra = chatrepo.MessageExtra{Contact: &chatrepo.ContactMeta{DisplayName: display, Contacts: entries}}
	} else {
		single := req
		if len(req.Contacts) == 1 {
			single.DisplayName = req.Contacts[0].DisplayName
			single.Phone = req.Contacts[0].Phone
			single.VCard = req.Contacts[0].VCard
		}
		if single.DisplayName == "" && single.VCard != "" {
			single.DisplayName = vcardDisplayName(single.VCard)
		}
		id, err = mth.handler.client.SendContact(r.Context(), chatID, single.DisplayName, single.Phone, single.VCard)
		extra = chatrepo.MessageExtra{Contact: &chatrepo.ContactMeta{
			DisplayName: single.DisplayName,
			Contacts:    []chatrepo.ContactEntry{{DisplayName: single.DisplayName, VCard: single.VCard}},
		}}
	}
	if err != nil {
		mth.handler.sendError(w, http.StatusInternalServerError, err.Error())
		return
	}

	display := extra.Contact.DisplayName
	if display == "" {
		display = "[Kontak]"
	}
	mth.saveSentRow(chatID, id, display, "contact", &extra, false)
	mth.handler.sendSuccess(w, map[string]interface{}{"id": id})
}

func (mth *MessageTypeHandler) ForwardMessage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	vars := mux.Vars(r)
	msgID := vars["id"]

	var req dto.ForwardMessageRequest
	if err := mth.handler.readJSON(r, &req); err != nil {
		mth.handler.sendError(w, http.StatusBadRequest, err.Error())
		return
	}
	if mth.handler.msgRepo == nil {
		mth.handler.sendError(w, http.StatusInternalServerError, "Message repository not configured")
		return
	}

	stored, err := mth.handler.msgRepo.GetMessageByID(msgID)
	if err != nil {
		mth.handler.sendError(w, http.StatusNotFound, "message not found")
		return
	}

	raw, rawErr := mth.handler.msgRepo.GetMessageRawProto(msgID)
	useFallback := rawErr != nil || len(raw) == 0

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()

	var fallbackBytes []byte
	var fallbackMime string
	if useFallback {
		switch stored.Type {
		case "image", "video", "gif", "document", "sticker", "audio", "ptt":
			if stored.MediaURL == "" || !strings.HasPrefix(stored.MediaURL, "/media/") {
				mth.handler.sendError(w, http.StatusNotFound, "message media not available for forwarding")
				return
			}
			data, _, lerr := mth.loadMediaBytes(ctx, stored.MediaURL)
			if lerr != nil || len(data) == 0 {
				mth.handler.sendError(w, http.StatusNotFound, "message media not available for forwarding")
				return
			}
			fallbackBytes = data
			fallbackMime = http.DetectContentType(data)
		default:
			if strings.TrimSpace(stored.Content) == "" {
				mth.handler.sendError(w, http.StatusNotFound, "message proto not available")
				return
			}
		}
	}

	fwdExtra := cloneExtraForForward(stored.Extra)
	forwardedIDs := make(map[string]string, len(req.Targets))
	for _, target := range req.Targets {
		var fwdID string
		var fwdRaw []byte
		var ferr error
		if useFallback {
			fileName := stored.Content
			if strings.TrimSpace(fileName) == "" {
				fileName = filepath.Base(stored.MediaURL)
			}
			fwdID, fwdRaw, ferr = mth.handler.client.ForwardStoredFallback(
				ctx,
				target,
				stored.Type,
				stored.Content,
				fallbackBytes,
				fallbackMime,
				fileName,
			)
		} else {
			fwdID, fwdRaw, ferr = mth.handler.client.ForwardMessageWithProto(ctx, target, raw)
		}
		if ferr != nil {
			mth.handler.sendError(w, http.StatusInternalServerError, ferr.Error())
			return
		}
		forwardedIDs[target] = fwdID
		mth.handler.SaveAndBroadcastMessage(&chatrepo.Message{
			ID:        fwdID,
			ChatID:    target,
			From:      "me",
			To:        target,
			Content:   stored.Content,
			Timestamp: time.Now().Unix() * 1000,
			Status:    "sent",
			Type:      stored.Type,
			MediaURL:  stored.MediaURL,
			Extra:     fwdExtra,
			Forwarded: true,
			RawProto:  fwdRaw,
		})
	}

	mth.handler.sendSuccess(w, map[string]interface{}{"ids": forwardedIDs})
}

func cloneExtraForForward(src *chatrepo.MessageExtra) *chatrepo.MessageExtra {
	if src == nil {
		return nil
	}
	copyExtra := *src
	copyExtra.Edits = nil
	copyExtra.EditedAt = 0
	copyExtra.Disappearing = nil
	copyExtra.StatusReply = nil
	if len(src.Mentions) > 0 {
		copyExtra.Mentions = append([]string(nil), src.Mentions...)
	}
	if copyExtra.Poll == nil &&
		copyExtra.Location == nil &&
		copyExtra.Contact == nil &&
		copyExtra.ViewOnce == nil &&
		!copyExtra.GIF &&
		copyExtra.LinkPreview == nil &&
		len(copyExtra.Mentions) == 0 &&
		copyExtra.Thumbnail == "" &&
		copyExtra.StickerAudioURL == "" &&
		copyExtra.Album == nil &&
		copyExtra.Interactive == nil &&
		copyExtra.AI == nil {
		return nil
	}
	return &copyExtra
}

func vcardDisplayName(vcard string) string {
	for _, line := range strings.Split(vcard, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "FN:") {
			return strings.TrimPrefix(line, "FN:")
		}
	}
	return ""
}
