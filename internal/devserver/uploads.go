package devserver

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"openxcms/internal/forms"
)

// Attachments upload before the filing that uses them (ADR 0020). The real
// API streams them to staging in object storage; this server keeps them in
// memory. A filing claims its uploads at commit, checking each one again.

const (
	uploadTTL = 24 * time.Hour
	// MaxStagedBytes limits what this server holds in staged uploads.
	MaxStagedBytes = 256 << 20
)

type upload struct {
	ID        string `json:"uploadId"`
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	owner     string
	at        time.Time
	data      []byte
}

type uploadSet struct {
	mu     sync.Mutex
	byID   map[string]*upload
	staged int64
}

func newUploadSet() *uploadSet { return &uploadSet{byID: map[string]*upload{}} }

// pruneLocked drops uploads no filing used in time.
func (u *uploadSet) pruneLocked(now time.Time) {
	for id, up := range u.byID {
		if now.Sub(up.at) > uploadTTL {
			u.staged -= up.Size
			delete(u.byID, id)
		}
	}
}

// handleUpload stages one attachment: POST /api/v1/uploads?name=<file name>
// with the file's bytes as the body. It answers with the court's digest,
// which the filing page compares with its own.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	me := s.current(r)
	if me.UserID == "" {
		fail(w, http.StatusUnauthorized, "a development session is required")
		return
	}
	policy := forms.DefaultAttachmentPolicy
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, policy.MaxBytes))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("The file is larger than %d MB.", policy.MaxBytes>>20))
		return
	}
	if len(data) == 0 {
		fail(w, http.StatusBadRequest, "The file is empty.")
		return
	}
	mediaType := policy.SniffAttachment(data)
	if mediaType == "" {
		fail(w, http.StatusUnsupportedMediaType, "Only PDF files can be attached.")
		return
	}
	sum := sha256.Sum256(data)
	up := &upload{ID: rand.Text(), Name: forms.CleanFileName(r.URL.Query().Get("name")), MediaType: mediaType, Size: int64(len(data)),
		SHA256: hex.EncodeToString(sum[:]), owner: me.UserID, at: s.cfg.Now(), data: data}
	u := s.uploads
	u.mu.Lock()
	u.pruneLocked(up.at)
	if u.staged+up.Size > MaxStagedBytes {
		u.mu.Unlock()
		fail(w, http.StatusInsufficientStorage, "This development server is holding too many uploads. Restart it to clear them.")
		return
	}
	u.byID[up.ID] = up
	u.staged += up.Size
	u.mu.Unlock()
	writeJSON(w, http.StatusCreated, up)
}

// handleUploadStatus tells the uploader whether a staged upload is still
// held, so a restored draft can check its attachments again.
func (s *Server) handleUploadStatus(w http.ResponseWriter, r *http.Request) {
	me := s.current(r)
	u := s.uploads
	u.mu.Lock()
	u.pruneLocked(s.cfg.Now())
	up, ok := u.byID[r.PathValue("id")]
	u.mu.Unlock()
	if !ok || me.UserID == "" || up.owner != me.UserID {
		fail(w, http.StatusNotFound, "no such upload")
		return
	}
	writeJSON(w, http.StatusOK, up)
}

// claim takes a filing's uploads at commit, all or none: each must still be
// staged, belong to the filer, and have the digest the filer verified. It
// returns the uploads in order, or a reason the filer can act on.
func (u *uploadSet) claim(owner string, refs []forms.Attachment, now time.Time) ([]*upload, string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.pruneLocked(now)
	out := make([]*upload, len(refs))
	for i, a := range refs {
		up, ok := u.byID[a.Upload]
		title := strings.TrimSpace(a.Title)
		switch {
		case !ok || up.owner != owner:
			return nil, fmt.Sprintf("Attachment %d (%s) is no longer on the court's server. Add it again.", i+1, title)
		case up.SHA256 != a.SHA256:
			return nil, fmt.Sprintf("Attachment %d (%s) does not match the file the court received. Add it again.", i+1, title)
		}
		out[i] = up
	}
	for _, up := range out {
		delete(u.byID, up.ID)
		u.staged -= up.Size
	}
	return out, ""
}
