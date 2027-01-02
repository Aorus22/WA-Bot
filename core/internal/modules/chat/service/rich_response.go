package service

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	waTypes "go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	chatmodel "wa-bot/internal/modules/chat/model"
)

// AIResponsePlaceholder is stored in content when a rich AI response contains
// no readable text, image, source, or status payload.
const AIResponsePlaceholder = "[AI response]"

// EncryptedAIImage holds WhatsApp MMG encrypted media fields extracted from
// Muse's XMSGGenAIJarvisPayload (jarvis_envelope.file_metadata).
type EncryptedAIImage struct {
	DirectPath       string
	MediaKeyB64      string
	FileEncSHA256B64 string
	FileSHA256B64    string
	FileLength       uint64
	MediaType        string
	MimeType         string
}

// ParsedAIImageDownload describes a remote or encrypted image extracted from
// a rich response so callers can download it asynchronously without storing
// remote URLs or encryption keys in extra.ai.
type ParsedAIImageDownload struct {
	BlockIndex  int
	ImageIndex  int
	RemoteURL   string
	Encrypted   *EncryptedAIImage
	MimeType    string
	ExpiresAt   int64
	ContentHash string
}

// ParsedRichResponse holds the parsed plain text, structured extra.ai payload,
// and any remote image URLs that should be fetched into local storage.
type ParsedRichResponse struct {
	Audio     *waE2E.AudioMessage `json:"-"`
	Content   string
	Meta      *chatmodel.AIResponseMeta
	Downloads []ParsedAIImageDownload
	// IsEdit is true when the rich response arrived inside a MESSAGE_EDIT protocol message.
	IsEdit     bool
	TargetID   string
	EditedAtMs int64
}

// RichResponseExtraction locates a rich response inside a possibly wrapped message.
type RichResponseExtraction struct {
	Response   *waE2E.AIRichResponseMessage
	IsEdit     bool
	TargetID   string
	EditedAtMs int64
}

var aiPlaceholderRe = regexp.MustCompile(`\{\{([^\s}]+)\}\}([\s\S]*?)\{\{/[^\s}]+\}\}`)

// CleanAIPlaceholders replaces inline entity markers like {{IE_0}}text{{/IE_0}}
// with their readable inner text.
func CleanAIPlaceholders(text string) string {
	return aiPlaceholderRe.ReplaceAllString(text, "$2")
}

// IsSafeHTTPURL returns true when raw parses as an http or https URL with a host.
func IsSafeHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != ""
}

// ExtractRichResponse unwraps common message envelopes (MESSAGE_EDIT,
// BotForwardedMessage, BotInvokeMessage, EphemeralMessage, etc.) to locate
// an AIRichResponseMessage.
func ExtractRichResponse(msg *waE2E.Message) *RichResponseExtraction {
	return extractRichResponse(msg, 0, false, "", 0)
}

func extractRichResponse(msg *waE2E.Message, depth int, isEdit bool, targetID string, editedAtMs int64) *RichResponseExtraction {
	if msg == nil || depth > 8 {
		return nil
	}
	if r := msg.GetRichResponseMessage(); r != nil {
		return &RichResponseExtraction{
			Response:   r,
			IsEdit:     isEdit,
			TargetID:   targetID,
			EditedAtMs: editedAtMs,
		}
	}
	if pm := msg.GetProtocolMessage(); pm != nil && pm.GetType() == waE2E.ProtocolMessage_MESSAGE_EDIT && pm.GetEditedMessage() != nil {
		tid := targetID
		if tid == "" {
			tid = pm.GetKey().GetID()
		}
		ts := editedAtMs
		if pm.GetTimestampMS() > 0 {
			ts = pm.GetTimestampMS()
		}
		if found := extractRichResponse(pm.GetEditedMessage(), depth+1, true, tid, ts); found != nil {
			return found
		}
	}
	for _, inner := range []*waE2E.Message{
		msg.GetEditedMessage().GetMessage(),
		msg.GetBotForwardedMessage().GetMessage(),
		msg.GetBotInvokeMessage().GetMessage(),
		msg.GetBotTaskMessage().GetMessage(),
		msg.GetDeviceSentMessage().GetMessage(),
		msg.GetEphemeralMessage().GetMessage(),
		msg.GetViewOnceMessage().GetMessage(),
		msg.GetViewOnceMessageV2().GetMessage(),
		msg.GetViewOnceMessageV2Extension().GetMessage(),
	} {
		if found := extractRichResponse(inner, depth+1, isEdit, targetID, editedAtMs); found != nil {
			return found
		}
	}
	return nil
}

// UnwrapBotMessage unwraps BotForwardedMessage envelopes so forwarded bot
// payloads (text, images, rich responses) can be handled uniformly.
func UnwrapBotMessage(msg *waE2E.Message) *waE2E.Message {
	for i := 0; i < 8 && msg != nil; i++ {
		if inner := msg.GetBotForwardedMessage().GetMessage(); inner != nil {
			msg = inner
			continue
		}
		break
	}
	return msg
}

// AlbumChildParentID returns the parent album message ID if msg is a media item
// linked via MessageAssociation MEDIA_ALBUM.
func AlbumChildParentID(msg *waE2E.Message) string {
	if msg == nil {
		return ""
	}
	assoc := msg.GetMessageContextInfo().GetMessageAssociation()
	if assoc == nil || assoc.GetAssociationType() != waE2E.MessageAssociation_MEDIA_ALBUM {
		return ""
	}
	return strings.TrimSpace(assoc.GetParentMessageKey().GetID())
}

// ParseRichResponseOptions controls streaming/finality metadata for parsed responses.
type ParseRichResponseOptions struct {
	Assistant     string
	EditType      waTypes.BotEditType
	VersionTS     int64
	AudioURL      string
	ForceComplete bool
}

// ParseRichResponse parses an AIRichResponseMessage (from live, edit, or
// history paths) into clean text and structured extra.ai blocks.
func ParseRichResponse(r *waE2E.AIRichResponseMessage, opts ParseRichResponseOptions) *ParsedRichResponse {
	assistant := strings.TrimSpace(opts.Assistant)
	if assistant == "" {
		assistant = chatmodel.BotOther
	}
	data := r.GetUnifiedResponse().GetData()
	parsed := ParseRichResponseData(data, assistant, opts.EditType, opts.VersionTS, opts.ForceComplete)

	if parsed.Audio != nil {
		parsed.Meta.AudioURL = opts.AudioURL
	}
	// Older rich responses may carry text in submessages instead of unified_response.
	if len(parsed.Meta.Blocks) == 0 && r != nil && len(r.GetSubmessages()) > 0 {
		var texts []string
		for _, sub := range r.GetSubmessages() {
			if t := strings.TrimSpace(CleanAIPlaceholders(sub.GetMessageText())); t != "" {
				texts = append(texts, t)
			}
		}
		if len(texts) > 0 {
			joined := strings.Join(texts, "\n\n")
			parsed.Meta.Blocks = []chatmodel.AIBlock{{Type: "markdown", Text: joined}}
			parsed.Content = joined
		}
	}
	return parsed
}

// ParseRichResponseData parses the unified_response JSON blob directly.
// Unknown primitives and malformed individual sections never discard the rest
// of the answer, and completely unreadable payloads return a placeholder.
func ParseRichResponseData(data []byte, assistant string, editType waTypes.BotEditType, versionTS int64, forceComplete bool) *ParsedRichResponse {
	if strings.TrimSpace(assistant) == "" {
		assistant = chatmodel.BotOther
	}
	meta := &chatmodel.AIResponseMeta{
		Assistant: assistant,
		VersionTS: versionTS,
		Blocks:    []chatmodel.AIBlock{},
	}
	var audio *waE2E.AudioMessage
	var downloads []ParsedAIImageDownload
	hasInProgress := false

	if len(data) > 0 {
		var root struct {
			ResponseID         string            `json:"response_id"`
			Sections           []json.RawMessage `json:"sections"`
			PassthroughPayload struct {
				TypeName       string `json:"__typename"`
				JarvisEnvelope string `json:"jarvis_envelope"`
			} `json:"passthrough_payload"`
		}
		if err := json.Unmarshal(data, &root); err == nil {
			meta.ResponseID = root.ResponseID
			for _, rawSection := range root.Sections {
				var sec struct {
					ViewModel json.RawMessage `json:"view_model"`
				}
				if err := json.Unmarshal(rawSection, &sec); err != nil || len(sec.ViewModel) == 0 {
					continue
				}
				var vm struct {
					TypeName   string            `json:"__typename"`
					Primitive  json.RawMessage   `json:"primitive"`
					Primitives []json.RawMessage `json:"primitives"`
				}
				if err := json.Unmarshal(sec.ViewModel, &vm); err != nil {
					continue
				}
				var prims []json.RawMessage
				if len(vm.Primitive) > 0 && string(vm.Primitive) != "null" {
					prims = append(prims, vm.Primitive)
				}
				if len(vm.Primitives) > 0 {
					prims = append(prims, vm.Primitives...)
				}
				parseSectionPrimitives(prims, &meta.Blocks, &downloads, &hasInProgress)
			}

			if strings.TrimSpace(root.PassthroughPayload.JarvisEnvelope) != "" &&
				!hasAIImageBlock(meta.Blocks) {
				jImages, jDLs, track := parseJarvisEnvelope(root.PassthroughPayload.JarvisEnvelope)
				audio = track
				if audio != nil {
					keep := meta.Blocks[:0]
					for _, b := range meta.Blocks {
						if b.Type != "markdown" || !isJarvisUnsupportedMediaBoilerplate(b.Text) {
							keep = append(keep, b)
						}
					}
					meta.Blocks = keep
				}
				if len(jImages) > 0 {
					meta.Blocks, downloads = injectJarvisImages(meta.Blocks, downloads, jImages, jDLs)
				}
			}
		}
	}

	isFinal := forceComplete || editType == waTypes.EditTypeLast || editType == waTypes.EditTypeFull
	meta.Final = isFinal
	switch {
	case forceComplete:
		meta.Streaming = false
	case editType == waTypes.EditTypeFirst || editType == waTypes.EditTypeInner:
		meta.Streaming = true
	case isFinal:
		meta.Streaming = false
	default:
		meta.Streaming = hasInProgress
	}

	return &ParsedRichResponse{
		Audio:     audio,
		Content:   buildAIPlainText(meta.Blocks),
		Meta:      meta,
		Downloads: downloads,
	}
}

func parseSectionPrimitives(prims []json.RawMessage, blocks *[]chatmodel.AIBlock, downloads *[]ParsedAIImageDownload, hasInProgress *bool) {
	flushImages := func(pending *[]chatmodel.AIImage, pendingDLs *[]ParsedAIImageDownload) {
		if len(*pending) == 0 {
			return
		}
		blockIdx := len(*blocks)
		for _, dl := range *pendingDLs {
			dl.BlockIndex = blockIdx
			*downloads = append(*downloads, dl)
		}
		*blocks = append(*blocks, chatmodel.AIBlock{
			Type:   "images",
			Images: *pending,
		})
		*pending = nil
		*pendingDLs = nil
	}

	var pendingImages []chatmodel.AIImage
	var pendingDLs []ParsedAIImageDownload

	for _, rawPrim := range prims {
		if len(rawPrim) == 0 || string(rawPrim) == "null" {
			continue
		}
		var header struct {
			TypeName string `json:"__typename"`
		}
		if err := json.Unmarshal(rawPrim, &header); err != nil {
			continue
		}
		switch header.TypeName {
		case "GenAIImagePrimitive":
			img, dl := parseImagePrimitive(rawPrim)
			if img != nil {
				imgIdx := len(pendingImages)
				pendingImages = append(pendingImages, *img)
				if dl != nil {
					dl.ImageIndex = imgIdx
					pendingDLs = append(pendingDLs, *dl)
				}
			}
			continue
		case "GenAIImaginePrimitive":
			img, dl, generating := parseImaginePrimitive(rawPrim)
			if generating {
				*hasInProgress = true
			}
			if img != nil {
				imgIdx := len(pendingImages)
				pendingImages = append(pendingImages, *img)
				if dl != nil {
					dl.ImageIndex = imgIdx
					pendingDLs = append(pendingDLs, *dl)
				}
			}
			continue
		}

		// Flush any buffered images before appending a non-image block to keep section order.
		flushImages(&pendingImages, &pendingDLs)

		switch header.TypeName {
		case "GenAIMarkdownTextUXPrimitive", "FOATextPrimitive":
			var p struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(rawPrim, &p) == nil {
				text := strings.TrimSpace(CleanAIPlaceholders(p.Text))
				if text != "" {
					*blocks = append(*blocks, chatmodel.AIBlock{Type: "markdown", Text: text})
				}
			}
		case "GenAIMetadataTextPrimitive":
			var p struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(rawPrim, &p) == nil {
				if text := strings.TrimSpace(p.Text); text != "" {
					*blocks = append(*blocks, chatmodel.AIBlock{Type: "markdown", Text: text})
				}
			}
		case "GenAICodeUXPrimitive":
			var p struct {
				Language   string `json:"language"`
				CodeBlocks []struct {
					Content string `json:"content"`
				} `json:"code_blocks"`
			}
			if json.Unmarshal(rawPrim, &p) == nil {
				var sb strings.Builder
				for _, cb := range p.CodeBlocks {
					sb.WriteString(cb.Content)
				}
				if code := sb.String(); code != "" {
					*blocks = append(*blocks, chatmodel.AIBlock{
						Type:     "code",
						Language: strings.TrimSpace(p.Language),
						Code:     code,
					})
				}
			}
		case "GenATableUXPrimitive":
			var p struct {
				Rows []struct {
					Cells         []string `json:"cells"`
					MarkdownCells []struct {
						Text string `json:"text"`
					} `json:"markdown_cells"`
					IsHeader bool `json:"is_header"`
				} `json:"rows"`
			}
			if json.Unmarshal(rawPrim, &p) == nil && len(p.Rows) > 0 {
				rows := make([]chatmodel.AITableRow, 0, len(p.Rows))
				for _, r := range p.Rows {
					n := len(r.Cells)
					if len(r.MarkdownCells) > n {
						n = len(r.MarkdownCells)
					}
					if n == 0 {
						continue
					}
					cells := make([]string, n)
					for i := 0; i < n; i++ {
						if i < len(r.Cells) && strings.TrimSpace(r.Cells[i]) != "" {
							cells[i] = strings.TrimSpace(CleanAIPlaceholders(r.Cells[i]))
						} else if i < len(r.MarkdownCells) {
							cells[i] = strings.TrimSpace(CleanAIPlaceholders(r.MarkdownCells[i].Text))
						}
					}
					rows = append(rows, chatmodel.AITableRow{Cells: cells, IsHeader: r.IsHeader})
				}
				if len(rows) > 0 {
					*blocks = append(*blocks, chatmodel.AIBlock{Type: "table", Rows: rows})
				}
			}
		case "GenAILatexUXPrimitive":
			var p struct {
				LatexExpression string `json:"latex_expression"`
				Item            struct {
					LatexExpression string `json:"latex_expression"`
				} `json:"item"`
			}
			if json.Unmarshal(rawPrim, &p) == nil {
				expr := strings.TrimSpace(p.Item.LatexExpression)
				if expr == "" {
					expr = strings.TrimSpace(p.LatexExpression)
				}
				if expr != "" {
					*blocks = append(*blocks, chatmodel.AIBlock{Type: "latex", Latex: expr})
				}
			}
		case "GenAISearchResultPrimitive":
			var p struct {
				Sources []struct {
					SourceDisplayName string `json:"source_display_name"`
					SourceSubtitle    string `json:"source_subtitle"`
					SourceURL         string `json:"source_url"`
					// Favicon is intentionally not read or stored.
				} `json:"sources"`
			}
			if json.Unmarshal(rawPrim, &p) == nil && len(p.Sources) > 0 {
				var sources []chatmodel.AISource
				for _, s := range p.Sources {
					rawURL := strings.TrimSpace(s.SourceURL)
					if !IsSafeHTTPURL(rawURL) {
						continue
					}
					sources = append(sources, chatmodel.AISource{
						Name:     strings.TrimSpace(s.SourceDisplayName),
						Subtitle: strings.TrimSpace(s.SourceSubtitle),
						URL:      rawURL,
					})
				}
				if len(sources) > 0 {
					*blocks = append(*blocks, chatmodel.AIBlock{Type: "sources", Sources: sources})
				}
			}
		case "GenAIBotThinkingStatusPrimitive", "GenAIBotProgressStatusPrimitive":
			var p struct {
				Title        string `json:"title"`
				IsInProgress bool   `json:"is_in_progress"`
			}
			if json.Unmarshal(rawPrim, &p) == nil {
				if p.IsInProgress {
					*hasInProgress = true
				}
				if title := strings.TrimSpace(p.Title); title != "" || p.IsInProgress {
					*blocks = append(*blocks, chatmodel.AIBlock{
						Type:       "status",
						Title:      title,
						InProgress: p.IsInProgress,
					})
				}
			}
		case "GenAIProductItemCardPrimitive":
			var p struct {
				Title string `json:"title"`
			}
			if json.Unmarshal(rawPrim, &p) == nil {
				if title := strings.TrimSpace(p.Title); title != "" {
					*blocks = append(*blocks, chatmodel.AIBlock{Type: "markdown", Text: title})
				}
			}
		case "GenAITaskPrimitive":
			var p struct {
				Title    string `json:"title"`
				Subtitle string `json:"subtitle"`
			}
			if json.Unmarshal(rawPrim, &p) == nil {
				title := strings.TrimSpace(p.Title)
				sub := strings.TrimSpace(p.Subtitle)
				if sub != "" {
					if title != "" {
						title = title + " — " + sub
					} else {
						title = sub
					}
				}
				if title != "" {
					*blocks = append(*blocks, chatmodel.AIBlock{Type: "status", Title: title})
				}
			}
		case "GenAIDividerPrimitive":
			*blocks = append(*blocks, chatmodel.AIBlock{Type: "divider"})
		case "GenAISpacerPrimitive":
			// Pure layout spacing: skip.
		default:
			// Unknown primitive: ignore so the rest of the answer is preserved.
		}
	}

	flushImages(&pendingImages, &pendingDLs)
}

type rawMediaItem struct {
	URL                   string          `json:"url"`
	URLFallback           string          `json:"url_fallback"`
	MimeType              string          `json:"mime_type"`
	Width                 float64         `json:"width"`
	Height                float64         `json:"height"`
	ExpirationTimestampMs json.RawMessage `json:"expiration_timestamp_ms"`
}

func parseFlexibleInt64(raw json.RawMessage) int64 {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0
	}
	s = strings.Trim(s, `"`)
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int64(f)
	}
	return 0
}

func parseImagePrimitive(raw json.RawMessage) (*chatmodel.AIImage, *ParsedAIImageDownload) {
	var p struct {
		ContentHash  string        `json:"content_hash"`
		FullImage    *rawMediaItem `json:"full_image"`
		PreviewImage *rawMediaItem `json:"preview_image"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return nil, nil
	}
	media := p.FullImage
	if media == nil || strings.TrimSpace(media.URL) == "" {
		media = p.PreviewImage
	}
	if media == nil {
		return nil, nil
	}
	remote := strings.TrimSpace(media.URL)
	if !IsSafeHTTPURL(remote) {
		remote = strings.TrimSpace(media.URLFallback)
	}
	expiresAt := parseFlexibleInt64(media.ExpirationTimestampMs)
	img := &chatmodel.AIImage{
		MimeType:    strings.TrimSpace(media.MimeType),
		Width:       int(media.Width),
		Height:      int(media.Height),
		ExpiresAt:   expiresAt,
		ContentHash: strings.TrimSpace(p.ContentHash),
	}
	if IsSafeHTTPURL(remote) {
		return img, &ParsedAIImageDownload{
			RemoteURL:   remote,
			MimeType:    img.MimeType,
			ExpiresAt:   expiresAt,
			ContentHash: img.ContentHash,
		}
	}
	img.Failed = true
	return img, nil
}

func parseImaginePrimitive(raw json.RawMessage) (*chatmodel.AIImage, *ParsedAIImageDownload, bool) {
	var p struct {
		ImagineType string        `json:"imagine_type"`
		Media       *rawMediaItem `json:"media"`
		Status      struct {
			Status     string `json:"status"`
			UpdateText string `json:"update_text"`
		} `json:"status"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return nil, nil, false
	}
	status := strings.ToUpper(strings.TrimSpace(p.Status.Status))
	generating := status == "GENERATING"
	img := &chatmodel.AIImage{
		ImagineType: strings.TrimSpace(p.ImagineType),
		Status:      status,
		StatusText:  strings.TrimSpace(p.Status.UpdateText),
	}
	if status == "FAILED" {
		img.Failed = true
	}
	var dl *ParsedAIImageDownload
	if p.Media != nil {
		img.MimeType = strings.TrimSpace(p.Media.MimeType)
		img.Width = int(p.Media.Width)
		img.Height = int(p.Media.Height)
		img.ExpiresAt = parseFlexibleInt64(p.Media.ExpirationTimestampMs)
		remote := strings.TrimSpace(p.Media.URL)
		if !IsSafeHTTPURL(remote) {
			remote = strings.TrimSpace(p.Media.URLFallback)
		}
		if IsSafeHTTPURL(remote) {
			dl = &ParsedAIImageDownload{
				RemoteURL: remote,
				MimeType:  img.MimeType,
				ExpiresAt: img.ExpiresAt,
			}
		} else if !generating {
			img.Failed = true
		}
	} else if !generating && status != "READY" {
		img.Failed = true
	}
	return img, dl, generating
}

var jarvisMarkdownImageRe = regexp.MustCompile(`!\[[^\]]*\]\((sandbox://[^)\s]+)\)`)

func hasAIImageBlock(blocks []chatmodel.AIBlock) bool {
	for _, b := range blocks {
		if b.Type == "images" && len(b.Images) > 0 {
			return true
		}
	}
	return false
}

func stripBidiIsolates(s string) string {
	return strings.NewReplacer("\u2066", "", "\u2067", "", "\u2068", "", "\u2069", "").Replace(s)
}

func isJarvisUnsupportedMediaBoilerplate(text string) bool {
	clean := strings.ToLower(strings.TrimSpace(stripBidiIsolates(text)))
	return strings.HasPrefix(clean, "media in this message can be viewed in whatsapp")
}

func isJarvisPhotoPlaceholder(text string) bool {
	clean := strings.TrimSpace(stripBidiIsolates(text))
	return strings.HasPrefix(clean, "Photo:") || strings.HasPrefix(clean, "Foto:")
}

func parseJarvisEnvelope(rawEnvelope string) ([]chatmodel.AIImage, []ParsedAIImageDownload, *waE2E.AudioMessage) {
	var audio *waE2E.AudioMessage
	var env struct {
		FileMetadata map[string]struct {
			ContentHash    string `json:"content_hash"`
			Filename       string `json:"filename"`
			MimeType       string `json:"mime_type"`
			SizeBytes      uint64 `json:"size_bytes"`
			EncryptedMedia *struct {
				DirectPath       string `json:"direct_path"`
				MediaKeyB64      string `json:"media_key_b64"`
				FileEncSHA256B64 string `json:"file_enc_sha256_b64"`
				FileSHA256B64    string `json:"file_sha256_b64"`
				FileLength       uint64 `json:"file_length"`
				MediaType        string `json:"media_type"`
				MimeType         string `json:"mime_type"`
			} `json:"encrypted_media"`
		} `json:"file_metadata"`
		StreamEventRow struct {
			DisplayText string `json:"display_text"`
		} `json:"stream_event_row"`
	}
	if err := json.Unmarshal([]byte(rawEnvelope), &env); err != nil || len(env.FileMetadata) == 0 {
		return nil, nil, nil
	}

	// Preserve image order from stream_event_row.display_text, then append any
	// remaining keys in deterministic sorted order.
	seen := make(map[string]bool, len(env.FileMetadata))
	var orderedKeys []string
	for _, m := range jarvisMarkdownImageRe.FindAllStringSubmatch(env.StreamEventRow.DisplayText, -1) {
		key := m[1]
		if _, ok := env.FileMetadata[key]; ok && !seen[key] {
			seen[key] = true
			orderedKeys = append(orderedKeys, key)
		}
	}
	var rest []string
	for key := range env.FileMetadata {
		if !seen[key] {
			rest = append(rest, key)
		}
	}
	sort.Strings(rest)
	orderedKeys = append(orderedKeys, rest...)

	var images []chatmodel.AIImage
	var downloads []ParsedAIImageDownload
	for _, key := range orderedKeys {
		entry := env.FileMetadata[key]
		em := entry.EncryptedMedia
		if em == nil {
			continue
		}
		mediaType := strings.ToLower(strings.TrimSpace(em.MediaType))
		mimeType := strings.ToLower(strings.TrimSpace(em.MimeType))
		if mimeType == "" {
			mimeType = strings.ToLower(strings.TrimSpace(entry.MimeType))
		}
		if mediaType == "audio" && strings.HasPrefix(mimeType, "audio/") && audio == nil {
			mediaKey, kerr := base64.StdEncoding.DecodeString(em.MediaKeyB64)
			enc, eerr := base64.StdEncoding.DecodeString(em.FileEncSHA256B64)
			hash, herr := base64.StdEncoding.DecodeString(em.FileSHA256B64)
			if kerr == nil && eerr == nil && herr == nil && len(mediaKey) == 32 && len(enc) == 32 && len(hash) == 32 && strings.HasPrefix(em.DirectPath, "/v/") {
				audio = &waE2E.AudioMessage{
					DirectPath:    proto.String(em.DirectPath),
					MediaKey:      mediaKey,
					FileEncSHA256: enc,
					FileSHA256:    hash,
					FileLength:    proto.Uint64(em.FileLength),
					Mimetype:      proto.String(mimeType),
				}
			}
		}
		isImage := mediaType == "image" || (mediaType == "" && strings.HasPrefix(mimeType, "image/"))
		if !isImage {
			continue
		}
		if strings.TrimSpace(em.DirectPath) == "" ||
			strings.TrimSpace(em.MediaKeyB64) == "" ||
			strings.TrimSpace(em.FileEncSHA256B64) == "" ||
			strings.TrimSpace(em.FileSHA256B64) == "" {
			continue
		}
		contentHash := strings.TrimSpace(entry.ContentHash)
		if contentHash == "" {
			contentHash = strings.TrimSpace(em.FileSHA256B64)
		}
		fileLen := em.FileLength
		if fileLen == 0 {
			fileLen = entry.SizeBytes
		}
		imgIdx := len(images)
		images = append(images, chatmodel.AIImage{
			MimeType:    mimeType,
			ContentHash: contentHash,
			Status:      "READY",
		})
		downloads = append(downloads, ParsedAIImageDownload{
			ImageIndex:  imgIdx,
			MimeType:    mimeType,
			ContentHash: contentHash,
			Encrypted: &EncryptedAIImage{
				DirectPath:       strings.TrimSpace(em.DirectPath),
				MediaKeyB64:      strings.TrimSpace(em.MediaKeyB64),
				FileEncSHA256B64: strings.TrimSpace(em.FileEncSHA256B64),
				FileSHA256B64:    strings.TrimSpace(em.FileSHA256B64),
				FileLength:       fileLen,
				MediaType:        mediaType,
				MimeType:         mimeType,
			},
		})
	}
	return images, downloads, audio
}

func injectJarvisImages(
	blocks []chatmodel.AIBlock,
	existingDLs []ParsedAIImageDownload,
	images []chatmodel.AIImage,
	newDLs []ParsedAIImageDownload,
) ([]chatmodel.AIBlock, []ParsedAIImageDownload) {
	out := make([]chatmodel.AIBlock, 0, len(blocks)+1)
	imgBlockIdx := -1
	inserted := false
	for _, b := range blocks {
		if b.Type == "markdown" {
			if isJarvisUnsupportedMediaBoilerplate(b.Text) {
				continue
			}
			if isJarvisPhotoPlaceholder(b.Text) {
				if !inserted {
					imgBlockIdx = len(out)
					out = append(out, chatmodel.AIBlock{Type: "images", Images: images})
					inserted = true
				}
				continue
			}
		}
		out = append(out, b)
	}
	if !inserted {
		imgBlockIdx = len(out)
		out = append(out, chatmodel.AIBlock{Type: "images", Images: images})
	}
	for i := range newDLs {
		newDLs[i].BlockIndex = imgBlockIdx
	}
	return out, append(existingDLs, newDLs...)
}

func buildAIPlainText(blocks []chatmodel.AIBlock) string {
	var parts []string
	var sourceNames []string
	imageCount := 0
	generating := false
	allFailed := true
	firstStatus := ""

	for _, b := range blocks {
		switch b.Type {
		case "markdown":
			if t := strings.TrimSpace(b.Text); t != "" {
				parts = append(parts, t)
			}
		case "code":
			if b.Code != "" {
				fence := "```"
				if b.Language != "" {
					fence += b.Language
				}
				parts = append(parts, fence+"\n"+strings.TrimRight(b.Code, "\n")+"\n```")
			}
		case "table":
			var lines []string
			for _, row := range b.Rows {
				lines = append(lines, "| "+strings.Join(row.Cells, " | ")+" |")
				if row.IsHeader {
					sep := make([]string, len(row.Cells))
					for i := range sep {
						sep[i] = "---"
					}
					lines = append(lines, "| "+strings.Join(sep, " | ")+" |")
				}
			}
			if len(lines) > 0 {
				parts = append(parts, strings.Join(lines, "\n"))
			}
		case "latex":
			if t := strings.TrimSpace(b.Latex); t != "" {
				parts = append(parts, t)
			}
		case "images":
			imageCount += len(b.Images)
			for _, img := range b.Images {
				if img.Status == "GENERATING" {
					generating = true
				}
				if !img.Failed {
					allFailed = false
				}
			}
		case "sources":
			for _, s := range b.Sources {
				if s.Name != "" {
					sourceNames = append(sourceNames, s.Name)
				} else {
					sourceNames = append(sourceNames, s.URL)
				}
			}
		case "status":
			if firstStatus == "" && strings.TrimSpace(b.Title) != "" {
				firstStatus = strings.TrimSpace(b.Title)
			}
		}
	}

	if len(parts) > 0 {
		return strings.Join(parts, "\n\n")
	}
	if imageCount > 0 {
		if generating {
			return "[Generating image...]"
		}
		if allFailed {
			return "[Image unavailable]"
		}
		if imageCount == 1 {
			return "[Image]"
		}
		return fmt.Sprintf("[%d images]", imageCount)
	}
	if len(sourceNames) > 0 {
		return "Sources: " + strings.Join(sourceNames, ", ")
	}
	if firstStatus != "" {
		return firstStatus
	}
	return AIResponsePlaceholder
}
