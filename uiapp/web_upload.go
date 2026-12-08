//go:build js

package uiapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"syscall/js"
)

func (b *WebBackend) UploadArchive(ctx context.Context, filename string, archive io.Reader) (string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(part, archive); err != nil {
		return "", err
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+"/api/archive", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-Modkeeper-Request", "1")
	response, err := b.client.Do(req)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return "", fmt.Errorf("archive upload failed (%s): %s", response.Status, strings.TrimSpace(string(data)))
	}
	var result struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		return "", err
	}
	if result.Error != "" {
		return "", errors.New(result.Error)
	}
	return result.Path, nil
}

// UploadBrowserFile passes a browser File or Blob directly to fetch/FormData.
// Unlike UploadArchive, it does not copy the file bytes into Go memory. MyGo's
// current drop callback does not expose this value, so callers need a native
// browser file-selection bridge before they can use this path.
func (b *WebBackend) UploadBrowserFile(ctx context.Context, file js.Value) (string, error) {
	form := js.Global().Get("FormData").New()
	nameValue := file.Get("name")
	name := ""
	if nameValue.Type() == js.TypeString {
		name = nameValue.String()
	}
	if name == "" {
		name = "archive"
	}
	form.Call("append", "file", file, name)
	controller := js.Global().Get("AbortController").New()
	stop := context.AfterFunc(ctx, func() { controller.Call("abort") })
	defer stop()
	options := js.ValueOf(map[string]any{"method": "POST"})
	options.Set("body", form)
	options.Set("signal", controller.Get("signal"))
	headers := js.Global().Get("Headers").New()
	headers.Call("set", "X-Modkeeper-Request", "1")
	options.Set("headers", headers)
	response, err := awaitJSPromise(js.Global().Call("fetch", b.baseURL+"/api/archive", options))
	if err != nil {
		return "", err
	}
	if !response.Get("ok").Bool() {
		return "", fmt.Errorf("archive upload failed (%d)", response.Get("status").Int())
	}
	value, err := awaitJSPromise(response.Call("json"))
	if err != nil {
		return "", err
	}
	data := js.Global().Get("JSON").Call("stringify", value).String()
	var result struct {
		Path  string `json:"path"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return "", err
	}
	if result.Error != "" {
		return "", errors.New(result.Error)
	}
	return result.Path, nil
}

func awaitJSPromise(promise js.Value) (js.Value, error) {
	type settled struct {
		value js.Value
		err   string
	}
	result := make(chan settled, 1)
	resolve := js.FuncOf(func(_ js.Value, args []js.Value) any { result <- settled{value: args[0]}; return nil })
	reject := js.FuncOf(func(_ js.Value, args []js.Value) any {
		message := "browser request failed"
		if len(args) > 0 {
			message = args[0].String()
		}
		result <- settled{err: message}
		return nil
	})
	defer resolve.Release()
	defer reject.Release()
	promise.Call("then", resolve, reject)
	value := <-result
	if value.err != "" {
		return js.Undefined(), errors.New(value.err)
	}
	return value.value, nil
}
