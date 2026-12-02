package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
)

type mediaBody struct {
	model  string
	fields map[string]json.RawMessage
	form   *multipart.Form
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
		err = r.ParseMultipartForm(1 << 20)
		body.form = r.MultipartForm
		if err == nil {
			models := body.form.Value["model"]
			if len(models) == 1 && len(body.form.File["model"]) == 0 {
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
		if errors.As(err, &tooLarge) || errors.Is(err, multipart.ErrMessageTooLarge) {
			return mediaBody{}, http.StatusRequestEntityTooLarge, errors.New("media upload exceeds the size limit")
		}
		return mediaBody{}, http.StatusBadRequest, errors.New("media request requires a valid body with one model name")
	}
	return body, 0, nil
}

func (body mediaBody) close() {
	if body.form != nil {
		_ = body.form.RemoveAll()
	}
}

func (body mediaBody) forModel(model string) (io.ReadCloser, string, int64, error) {
	if body.form == nil {
		name, err := json.Marshal(model)
		if err != nil {
			return nil, "", 0, err
		}
		body.fields["model"] = name
		encoded, err := json.Marshal(body.fields)
		return io.NopCloser(bytes.NewReader(encoded)), "application/json", int64(len(encoded)), err
	}
	reader, pipe := io.Pipe()
	writer := multipart.NewWriter(pipe)
	stream := &multipartBodyStream{PipeReader: reader, done: make(chan struct{})}
	go func() {
		defer close(stream.done)
		err := writeMediaForm(writer, body.form, model)
		if err == nil {
			err = writer.Close()
		}
		_ = pipe.CloseWithError(err)
	}()
	return stream, writer.FormDataContentType(), -1, nil
}

type multipartBodyStream struct {
	*io.PipeReader
	done chan struct{}
}

func (stream *multipartBodyStream) Close() error {
	err := stream.PipeReader.Close()
	<-stream.done
	return err
}

func writeMediaForm(writer *multipart.Writer, form *multipart.Form, model string) error {
	if err := writer.WriteField("model", model); err != nil {
		return err
	}
	for name, values := range form.Value {
		if name == "model" {
			continue
		}
		for _, value := range values {
			if err := writer.WriteField(name, value); err != nil {
				return err
			}
		}
	}
	for _, files := range form.File {
		for _, file := range files {
			if err := copyMediaFile(writer, file); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyMediaFile(writer *multipart.Writer, file *multipart.FileHeader) error {
	source, err := file.Open()
	if err != nil {
		return fmt.Errorf("open uploaded media: %w", err)
	}
	defer source.Close()
	part, err := writer.CreatePart(file.Header)
	if err != nil {
		return err
	}
	_, err = io.Copy(part, source)
	return err
}
