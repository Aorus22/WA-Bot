package httpx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/gorilla/mux"
)

type MultipartFileHeader struct {
	Filename string
	Size     int64
}

// AllowSlowTransfer lifts the server's write timeout for this response. Media needs it:
// a video player reads only as fast as it plays, and stops reading while paused. The
// timeout applies again to the connection's next request.
func AllowSlowTransfer(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
}

func WriteJSON(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}

func WriteJSONStatus(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func WriteError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func WriteSuccess(w http.ResponseWriter, data map[string]interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if data == nil {
		data = make(map[string]interface{})
	}
	if _, ok := data["status"]; !ok {
		data["status"] = "success"
	}
	_ = json.NewEncoder(w).Encode(data)
}

func PathVar(r *http.Request, key string) string {
	return mux.Vars(r)[key]
}

func QueryParam(r *http.Request, key string) string {
	return r.URL.Query().Get(key)
}

func ReadJSON(r *http.Request, v interface{}) error {
	return json.NewDecoder(r.Body).Decode(v)
}

func ReadMultipartFile(r *http.Request, fieldName string) ([]byte, *MultipartFileHeader, error) {
	if err := r.ParseMultipartForm(50 << 20); err != nil {
		return nil, nil, fmt.Errorf("failed to parse form: %w", err)
	}

	file, header, err := r.FormFile(fieldName)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get file: %w", err)
	}
	defer file.Close()

	data := make([]byte, header.Size)
	if _, err := file.Read(data); err != nil {
		return nil, nil, fmt.Errorf("failed to read file: %w", err)
	}

	return data, &MultipartFileHeader{
		Filename: header.Filename,
		Size:     header.Size,
	}, nil
}

// ValidateSecretValue checks the API secret; when API_SECRET is unset the
// default matches the frontends' fallback.
func ValidateSecretValue(secret string) bool {
	apiSecret := os.Getenv("API_SECRET")
	if apiSecret == "" {
		apiSecret = "default-secret"
	}
	return secret == apiSecret
}
