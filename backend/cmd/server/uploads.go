package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "golang.org/x/image/webp"
)

const (
	maxImageBytes    = 8 << 20
	maxUploadRequest = maxImageBytes + 64<<10
	maxImagePixels   = 16_000_000
	maxStoredBytes   = 512 << 20
	maxStoredFiles   = 4096
)

var errUploadQuota = errors.New("image storage limit reached")

// Image decoding uses more memory than the compressed upload.
var imageDecoders = make(chan struct{}, 2)

type uploadStorage struct {
	dir       string
	mu        sync.Mutex
	usedBytes int64
	fileCount int
}

func openUploadStorage(dir string) (*uploadStorage, error) {
	if err := os.MkdirAll(dir, 0750); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	storage := &uploadStorage{dir: dir}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		storage.usedBytes += info.Size()
		storage.fileCount++
	}
	return storage, nil
}

type imageType struct {
	extension   string
	contentType string
}

var imageTypes = map[string]imageType{
	"jpeg": {extension: ".jpg", contentType: "image/jpeg"},
	"png":  {extension: ".png", contentType: "image/png"},
	"gif":  {extension: ".gif", contentType: "image/gif"},
	"webp": {extension: ".webp", contentType: "image/webp"},
}

func (app *application) uploadImage(w http.ResponseWriter, r *http.Request) {
	if _, ok := app.requireUser(w, r); !ok {
		return
	}
	if r.ContentLength > maxUploadRequest {
		writeError(w, http.StatusRequestEntityTooLarge, "图片最多 8 MiB")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadRequest)
	if err := r.ParseMultipartForm(512 << 10); err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			writeError(w, http.StatusRequestEntityTooLarge, "图片最多 8 MiB")
		} else {
			writeError(w, http.StatusBadRequest, "请用 multipart 表单的 file 字段上传图片")
		}
		return
	}
	defer r.MultipartForm.RemoveAll()
	if len(r.MultipartForm.File["file"]) != 1 {
		writeError(w, http.StatusBadRequest, "每次应上传一张图片")
		return
	}
	file, info, err := r.FormFile("file")
	if err != nil {
		app.internalError(w, "open multipart image", err)
		return
	}
	defer file.Close()
	if info.Size > maxImageBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "图片最多 8 MiB")
		return
	}
	cfg, format, err := image.DecodeConfig(file)
	fileType, allowed := imageTypes[format]
	if err != nil || !allowed {
		writeError(w, http.StatusUnsupportedMediaType, "仅支持 JPEG、PNG、GIF 和 WebP 图片")
		return
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImagePixels/cfg.Height {
		writeError(w, http.StatusUnprocessableEntity, "图片最多 1600 万像素")
		return
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		app.internalError(w, "rewind uploaded image", err)
		return
	}
	select {
	case imageDecoders <- struct{}{}:
	case <-r.Context().Done():
		return
	}
	_, _, err = image.Decode(file)
	<-imageDecoders
	if err != nil {
		writeError(w, http.StatusUnsupportedMediaType, "图片损坏或无法解码")
		return
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		app.internalError(w, "rewind decoded image", err)
		return
	}
	name, err := app.uploads.saveImage(file, info.Size, fileType)
	if errors.Is(err, errUploadQuota) {
		writeError(w, http.StatusConflict, "图片存储已达 512 MiB 或 4096 个文件上限，请联系管理员")
		return
	}
	if err != nil {
		app.internalError(w, "save uploaded image", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"url": "/uploads/" + name})
}

func (s *uploadStorage) saveImage(src io.Reader, size int64, fileType imageType) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fileCount >= maxStoredFiles || size > maxStoredBytes-s.usedBytes {
		return "", errUploadQuota
	}
	tmp, err := os.CreateTemp(s.dir, ".upload-*")
	if err != nil {
		return "", err
	}
	committed := false
	defer func() {
		tmp.Close()
		if committed {
			return
		}
		if err := os.Remove(tmp.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
			// Keep space reserved for an incomplete file that cleanup could not remove.
			s.usedBytes += size
			s.fileCount++
		}
	}()
	if _, err := io.CopyN(tmp, src, size); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}

	var id [24]byte
	rand.Read(id[:])
	name := hex.EncodeToString(id[:]) + fileType.extension
	if err := os.Rename(tmp.Name(), filepath.Join(s.dir, name)); err != nil {
		return "", err
	}
	s.usedBytes += size
	s.fileCount++
	committed = true
	return name, nil
}

func (app *application) serveImage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ext := filepath.Ext(name)
	id := strings.TrimSuffix(name, ext)
	if len(id) != 48 || strings.ToLower(id) != id {
		writeError(w, http.StatusNotFound, "图片不存在")
		return
	}
	if _, err := hex.DecodeString(id); err != nil {
		writeError(w, http.StatusNotFound, "图片不存在")
		return
	}
	contentType := ""
	for _, candidate := range imageTypes {
		if ext == candidate.extension {
			contentType = candidate.contentType
			break
		}
	}
	if contentType == "" {
		writeError(w, http.StatusNotFound, "图片不存在")
		return
	}

	file, err := os.Open(filepath.Join(app.uploads.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "图片不存在")
		return
	}
	if err != nil {
		app.internalError(w, "open stored image", err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		app.internalError(w, "stat stored image", err)
		return
	}
	if !info.Mode().IsRegular() {
		writeError(w, http.StatusNotFound, "图片不存在")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, name, info.ModTime(), file)
}
