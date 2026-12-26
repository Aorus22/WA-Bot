package model

type MediaType string

const (
	MediaTypeImage    MediaType = "image"
	MediaTypeVideo    MediaType = "video"
	MediaTypeGif      MediaType = "gif"
	MediaTypeDocument MediaType = "document"
	MediaTypeAudio    MediaType = "audio"
	MediaTypePTT      MediaType = "ptt"
	MediaTypeVoice    MediaType = "voice"
)

type Media struct {
	Data       []byte
	Type       MediaType
	IsAnimated bool
}

type UploadResult struct {
	URL           string
	DirectPath    string
	MediaKey      []byte
	FileEncSHA256 []byte
	FileSHA256    []byte
	FileLength    uint64
}
