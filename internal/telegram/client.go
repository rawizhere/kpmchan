package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	callTimeout     = 75 * time.Second
	transferTimeout = 10 * time.Minute
)

// APIError is a refusal from Telegram.
type APIError struct {
	Code        int    `json:"error_code"`
	Description string `json:"description"`
	Parameters  struct {
		RetryAfter int   `json:"retry_after"`
		MigrateTo  int64 `json:"migrate_to_chat_id"`
	} `json:"parameters"`
}

func (e *APIError) Error() string { return fmt.Sprintf("telegram %d: %s", e.Code, e.Description) }

// refused reports whether Telegram will never accept this very request.
func refused(err error) bool {
	api, ok := errors.AsType[*APIError](err)
	return ok && (api.Code == http.StatusBadRequest || api.Code == http.StatusRequestEntityTooLarge) && api.Parameters.MigrateTo == 0
}

type client struct {
	api   string
	token string
	http  *http.Client
}

type inputFile struct {
	field string
	name  string
	path  string
}

// call sends JSON. A nil out ignores the result.
func (c *client) call(ctx context.Context, method string, params map[string]any, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return c.post(ctx, method, "application/json", bytes.NewReader(body), out)
}

// upload streams files from disk, so large ones never sit in memory.
func (c *client) upload(ctx context.Context, method string, params map[string]any, files []inputFile, out any) error {
	ctx, cancel := context.WithTimeout(ctx, transferTimeout)
	defer cancel()
	pr, pw := io.Pipe()
	form := multipart.NewWriter(pw)
	go func() { pw.CloseWithError(errors.Join(writeForm(form, params, files), form.Close())) }()
	defer func() { _ = pr.Close() }()
	return c.post(ctx, method, form.FormDataContentType(), pr, out)
}

func writeForm(form *multipart.Writer, params map[string]any, files []inputFile) error {
	for _, name := range slices.Sorted(maps.Keys(params)) {
		text, ok := params[name].(string)
		if !ok {
			data, err := json.Marshal(params[name])
			if err != nil {
				return err
			}
			text = string(data)
		}
		if err := form.WriteField(name, text); err != nil {
			return err
		}
	}
	for _, f := range files {
		if err := writeFile(form, f); err != nil {
			return err
		}
	}
	return nil
}

func writeFile(form *multipart.Writer, f inputFile) error {
	src, err := os.Open(f.path)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	part, err := form.CreateFormFile(f.field, f.name)
	if err != nil {
		return err
	}
	_, err = io.Copy(part, src)
	return err
}

func (c *client) post(ctx context.Context, method, contentType string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.api+"/bot"+c.token+"/"+method, body)
	if err != nil {
		return hideURL(err)
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := c.http.Do(req)
	if err != nil {
		return hideURL(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var answer struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		APIError
	}
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil {
		return fmt.Errorf("telegram %s: status %d: %w", method, resp.StatusCode, err)
	}
	if !answer.OK {
		return &answer.APIError
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(answer.Result, out)
}

// download opens a file by its id. A Bot API server in local mode answers with a path on disk.
func (c *client) download(ctx context.Context, fileID string) (io.ReadCloser, error) {
	var file struct {
		Path string `json:"file_path"`
	}
	if err := c.call(ctx, "getFile", map[string]any{"file_id": fileID}, &file); err != nil {
		return nil, err
	}
	if filepath.IsAbs(file.Path) {
		return os.Open(file.Path)
	}
	ctx, cancel := context.WithTimeout(ctx, transferTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.api+"/file/bot"+c.token+"/"+file.Path, nil)
	if err != nil {
		cancel()
		return nil, hideURL(err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		cancel()
		return nil, hideURL(err)
	}
	if resp.StatusCode != http.StatusOK {
		cancel()
		_ = resp.Body.Close()
		return nil, fmt.Errorf("telegram file: status %d", resp.StatusCode)
	}
	return &transfer{resp.Body, cancel}, nil
}

type transfer struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (t *transfer) Close() error {
	defer t.cancel()
	return t.ReadCloser.Close()
}

// hideURL drops the address from an error, because it contains the bot token.
func hideURL(err error) error {
	if u, ok := errors.AsType[*url.Error](err); ok {
		return fmt.Errorf("telegram: %w", u.Err)
	}
	return err
}
