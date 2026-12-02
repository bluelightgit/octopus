package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"

	"github.com/bluelightgit/octopus/internal/conf"
	"github.com/bluelightgit/octopus/internal/objectstore"
	"github.com/bluelightgit/octopus/internal/utils/log"
)

var errMediaStaging = errors.New("media upload staging is unavailable")

type mediaBody struct {
	model  string
	fields map[string]json.RawMessage
	form   *mediaForm
}

type mediaForm struct {
	values  map[string][]string
	files   map[string][]mediaFile
	cleanup func()
}

type mediaFile struct {
	header textproto.MIMEHeader
	size   int64
	open   func(context.Context) (io.ReadCloser, error)
}

func parseMediaBody(w http.ResponseWriter, r *http.Request, contentType string, limit int64) (mediaBody, int, error) {
	if r.ContentLength > limit {
		return mediaBody{}, http.StatusRequestEntityTooLarge, errors.New("media upload exceeds the size limit")
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	var body mediaBody
	var err error
	switch contentType {
	case "application/json":
		var raw []byte
		raw, err = io.ReadAll(r.Body)
		if err == nil {
			err = json.Unmarshal(raw, &body.fields)
		}
		if err == nil {
			err = json.Unmarshal(body.fields["model"], &body.model)
		}
	case "multipart/form-data":
		if objects := conf.AppConfig.RelayBodyStorage.Objects(); objects != nil {
			body.form, err = readS3MediaForm(r, objects)
		} else {
			body.form, err = readLocalMediaForm(r)
		}
		if err == nil {
			models := body.form.values["model"]
			if len(models) == 1 && len(body.form.files["model"]) == 0 {
				body.model = models[0]
			}
		}
	default:
		return mediaBody{}, http.StatusUnsupportedMediaType, errors.New("unsupported media request content type")
	}
	body.model = strings.TrimSpace(body.model)
	if err != nil || body.model == "" {
		body.close()
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge), errors.Is(err, multipart.ErrMessageTooLarge):
			return mediaBody{}, http.StatusRequestEntityTooLarge, errors.New("media upload exceeds the size limit")
		case errors.Is(err, errMediaStaging):
			log.Warnf("failed to stage media upload: %v", err)
			return mediaBody{}, http.StatusServiceUnavailable, errMediaStaging
		default:
			return mediaBody{}, http.StatusBadRequest, errors.New("media request requires a valid body with one model name")
		}
	}
	return body, 0, nil
}

func readLocalMediaForm(r *http.Request) (*mediaForm, error) {
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
		return nil, err
	}
	form := &mediaForm{
		values:  r.MultipartForm.Value,
		files:   make(map[string][]mediaFile, len(r.MultipartForm.File)),
		cleanup: func() { _ = r.MultipartForm.RemoveAll() },
	}
	for name, files := range r.MultipartForm.File {
		for _, file := range files {
			form.files[name] = append(form.files[name], mediaFile{
				header: file.Header,
				size:   file.Size,
				open:   func(context.Context) (io.ReadCloser, error) { return file.Open() },
			})
		}
	}
	return form, nil
}

func readS3MediaForm(r *http.Request, objects *objectstore.Store) (*mediaForm, error) {
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	var keys []string
	form := &mediaForm{
		values: make(map[string][]string),
		files:  make(map[string][]mediaFile),
		cleanup: func() {
			if err := objects.DeleteTemporary(ctx, keys...); err != nil {
				log.Warnf("failed to remove staged media: %v", err)
			}
		},
	}
	formComplete := false
	defer func() {
		if !formComplete {
			form.cleanup()
		}
	}()

	remainingValues := int64(10 << 20)
	remainingFileHeaders := 10000
	for parts := 0; ; parts++ {
		part, err := reader.NextPart()
		if err == io.EOF {
			formComplete = true
			return form, nil
		}
		if err != nil {
			return nil, err
		}
		if parts >= 1000 {
			return nil, multipart.ErrMessageTooLarge
		}
		name := part.FormName()
		if name == "" {
			continue
		}
		if part.FileName() == "" {
			value, err := io.ReadAll(io.LimitReader(part, remainingValues+1))
			if err != nil {
				return nil, err
			}
			remainingValues -= int64(len(value))
			if remainingValues < 0 {
				return nil, multipart.ErrMessageTooLarge
			}
			form.values[name] = append(form.values[name], string(value))
			continue
		}

		for _, values := range part.Header {
			remainingFileHeaders -= len(values)
		}
		if remainingFileHeaders < 0 {
			return nil, multipart.ErrMessageTooLarge
		}

		key := objectstore.NewKey(objectstore.Staging, ".media")
		keys = append(keys, key)
		var size mediaPartSize
		if err := objects.Put(ctx, key, "application/octet-stream", io.TeeReader(part, &size)); err != nil {
			return nil, fmt.Errorf("%w: %w", errMediaStaging, err)
		}
		form.files[name] = append(form.files[name], mediaFile{
			header: part.Header,
			size:   int64(size),
			open:   func(ctx context.Context) (io.ReadCloser, error) { return objects.Open(ctx, key) },
		})
	}
}

type mediaPartSize int64

func (size *mediaPartSize) Write(p []byte) (int, error) {
	*size += mediaPartSize(len(p))
	return len(p), nil
}

func (body mediaBody) close() {
	if body.form != nil {
		body.form.cleanup()
	}
}

func (body mediaBody) forModel(ctx context.Context, model string) (io.ReadCloser, string, int64, error) {
	if body.form == nil {
		name, err := json.Marshal(model)
		if err != nil {
			return nil, "", 0, err
		}
		body.fields["model"] = name
		encoded, err := json.Marshal(body.fields)
		return io.NopCloser(bytes.NewReader(encoded)), "application/json", int64(len(encoded)), err
	}
	ctx, cancel := context.WithCancel(ctx)
	reader, pipe := io.Pipe()
	writer := multipart.NewWriter(pipe)
	stream := &multipartBodyStream{PipeReader: reader, done: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(stream.done)
		err := writeMediaForm(ctx, writer, body.form, model)
		if err == nil {
			err = writer.Close()
		}
		_ = pipe.CloseWithError(err)
	}()
	return stream, writer.FormDataContentType(), -1, nil
}

type multipartBodyStream struct {
	*io.PipeReader
	done   chan struct{}
	cancel context.CancelFunc
}

func (stream *multipartBodyStream) Close() error {
	err := stream.PipeReader.Close()
	stream.cancel()
	<-stream.done
	return err
}

func writeMediaForm(ctx context.Context, writer *multipart.Writer, form *mediaForm, model string) error {
	if err := writer.WriteField("model", model); err != nil {
		return err
	}
	for name, values := range form.values {
		if name == "model" {
			continue
		}
		for _, value := range values {
			if err := writer.WriteField(name, value); err != nil {
				return err
			}
		}
	}
	for _, files := range form.files {
		for _, file := range files {
			if err := copyMediaFile(ctx, writer, file); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyMediaFile(ctx context.Context, writer *multipart.Writer, file mediaFile) error {
	source, err := file.open(ctx)
	if err != nil {
		return fmt.Errorf("open uploaded media: %w", err)
	}
	defer source.Close()
	part, err := writer.CreatePart(file.header)
	if err != nil {
		return err
	}
	_, err = io.Copy(part, source)
	return err
}
